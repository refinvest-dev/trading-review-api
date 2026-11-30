package book

import (
	"context"
	"errors"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Service struct {
	withTx    persistence.BookCreationTx
	nextID    func(context.Context) (book.ID, error)
	now       func() time.Time
	authorize func(context.Context, account.OwnerID) (int64, error)
}

func New(
	withTx persistence.BookCreationTx,
	nextID func(context.Context) (book.ID, error),
	now func() time.Time,
	authorize func(context.Context, account.OwnerID) (int64, error),
) (*Service, error) {
	if withTx == nil || nextID == nil || now == nil || authorize == nil {
		return nil, command.ErrUnavailable
	}

	return &Service{
		withTx:    withTx,
		nextID:    nextID,
		now:       now,
		authorize: authorize,
	}, nil
}

func (s *Service) Execute(ctx context.Context, cmd command.Command) (command.Result, error) {
	if s == nil || s.withTx == nil || s.nextID == nil || s.now == nil || s.authorize == nil {
		return command.Result{}, command.ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	ownerID, err := parseID(cmd.OwnerID)
	if err != nil {
		return command.Result{}, err
	}

	parentID, err := parseID(cmd.AccountID)
	if err != nil {
		return command.Result{}, err
	}

	if !validKey(cmd.Key) ||
		displayname.Validate(cmd.DisplayName) != nil ||
		cmd.ProductFamily != "LINEAR_PERPETUAL" ||
		cmd.PositionMode != "ONE_WAY" ||
		cmd.SettlementAsset != "USDT" ||
		!book.ValidReviewTimezoneText(cmd.ReviewTimezone) {
		return command.Result{}, command.ErrInvalidArgument
	}

	owner := account.OwnerID(ownerID)
	// The authority receipt is obtained outside both business transactions.
	revision, err := s.authorize(ctx, owner)
	if err != nil {
		return command.Result{}, err
	}
	if revision <= 0 {
		return command.Result{}, command.ErrAuthorityUnavailable
	}

	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	requestFingerprint := fingerprint(cmd)
	var result command.Result
	var replayed bool
	err = s.withTx(ctx, func(ctx context.Context, store persistence.BookCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, owner, revision); err != nil {
			return err
		}

		claim, err := store.Lookup(ctx, owner, cmd.Key)
		if err != nil {
			return err
		}

		if _, err := loadParent(ctx, store, owner, account.ID(parentID)); err != nil {
			return err
		}

		if claim.New {
			if !book.ValidReviewTimezone(cmd.ReviewTimezone) {
				return command.ErrInvalidTimezone
			}

			return nil
		}

		replayed = true
		result, err = replay(ctx, store, owner, account.ID(parentID), claim, requestFingerprint, cmd.ReviewTimezone)
		return err
	})
	if err != nil {
		return command.Result{}, err
	}

	if replayed {
		return result, nil
	}

	// Durable ID allocation and clock selection are outside the business Tx. A preflight miss is not authority.
	allocatedID, err := s.nextID(ctx)
	if err != nil {
		return command.Result{}, err
	}

	if allocatedID <= 0 {
		return command.Result{}, command.ErrIntegrity
	}

	createdAt := s.now()
	err = s.withTx(ctx, func(ctx context.Context, store persistence.BookCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, owner, revision); err != nil {
			return err
		}

		created, err := createOrReplay(ctx, store, owner, account.ID(parentID), cmd, allocatedID, createdAt, requestFingerprint)
		if err != nil {
			return err
		}

		result = created
		return nil
	})
	if err != nil {
		return command.Result{}, err
	}

	return result, nil
}

func createOrReplay(
	ctx context.Context,
	store persistence.BookCreationStore,
	owner account.OwnerID,
	parentID account.ID,
	cmd command.Command,
	allocatedID book.ID,
	createdAt time.Time,
	requestFingerprint string,
) (command.Result, error) {
	claim, err := store.Claim(ctx, owner, cmd.Key, requestFingerprint)
	if err != nil {
		return command.Result{}, err
	}

	parent, err := loadParent(ctx, store, owner, parentID)
	if err != nil {
		return command.Result{}, err
	}

	if !claim.New {
		return replay(ctx, store, owner, parentID, claim, requestFingerprint, cmd.ReviewTimezone)
	}

	newBook, err := book.New(parent, book.NewParams{
		ID:              allocatedID,
		DisplayName:     cmd.DisplayName,
		ProductFamily:   cmd.ProductFamily,
		PositionMode:    cmd.PositionMode,
		SettlementAsset: cmd.SettlementAsset,
		ReviewTimezone:  cmd.ReviewTimezone,
	}, createdAt)
	if err != nil {
		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}

	storedBook, err := store.Insert(ctx, newBook)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := validateInserted(storedBook, allocatedID, parentID, owner, cmd)
	if err != nil {
		return command.Result{}, err
	}

	if err := store.Complete(ctx, owner, cmd.Key, snapshot.ID); err != nil {
		return command.Result{}, err
	}

	return view(snapshot), nil
}

func validateInserted(
	storedBook *book.Book,
	allocatedID book.ID,
	parentID account.ID,
	owner account.OwnerID,
	cmd command.Command,
) (book.Snapshot, error) {
	snapshot, err := storedBook.Snapshot()
	if err != nil ||
		snapshot.ID != allocatedID ||
		snapshot.AccountID != account.ID(parentID) ||
		snapshot.Owner != owner ||
		snapshot.Venue != "BINANCE" ||
		snapshot.DisplayName != cmd.DisplayName ||
		snapshot.ProductFamily != cmd.ProductFamily ||
		snapshot.PositionMode != cmd.PositionMode ||
		snapshot.SettlementAsset != cmd.SettlementAsset ||
		snapshot.ReviewTimezone != cmd.ReviewTimezone ||
		snapshot.Status != account.Active ||
		snapshot.Version != 0 ||
		snapshot.DeletionGeneration != 0 ||
		snapshot.LatestLedgerRevisionID != nil ||
		!snapshot.CreatedAt.Equal(snapshot.UpdatedAt) {
		return book.Snapshot{}, command.ErrIntegrity
	}

	return snapshot, nil
}

func loadParent(
	ctx context.Context,
	store persistence.BookCreationStore,
	owner account.OwnerID,
	id account.ID,
) (*account.Account, error) {
	parent, err := store.LoadParentByID(ctx, owner, id)
	if err != nil {
		return nil, err
	}

	snapshot, err := parent.Snapshot()
	if err != nil || snapshot.ID != id || snapshot.Owner != owner || snapshot.Venue != "BINANCE" {
		return nil, command.ErrIntegrity
	}
	if snapshot.Status != account.Active {
		return nil, command.ErrDeleted
	}

	return parent, nil
}

func replay(
	ctx context.Context,
	store persistence.BookCreationStore,
	owner account.OwnerID,
	parentID account.ID,
	claim persistence.BookCreationClaim,
	requestFingerprint, reviewTimezone string,
) (command.Result, error) {
	if claim.BookID <= 0 || !validFingerprint(claim.Fingerprint) {
		return command.Result{}, command.ErrIntegrity
	}
	if claim.Fingerprint != requestFingerprint {
		return command.Result{}, command.ErrConflict
	}

	snapshot, err := store.LoadReplayByID(ctx, owner, claim.BookID)
	if err != nil {
		return command.Result{}, err
	}

	if snapshot.ValidatePersistedMetadata() != nil ||
		snapshot.ID != claim.BookID ||
		snapshot.Owner != owner ||
		snapshot.AccountID != parentID ||
		snapshot.Venue != "BINANCE" ||
		snapshot.ReviewTimezone != reviewTimezone {
		return command.Result{}, command.ErrIntegrity
	}
	if snapshot.Status != account.Active {
		return command.Result{}, command.ErrDeleted
	}

	return view(snapshot), nil
}

func view(s book.Snapshot) command.Result {
	return command.Result{
		ID:              strconv.FormatInt(int64(s.ID), 10),
		AccountID:       strconv.FormatInt(int64(s.AccountID), 10),
		Venue:           s.Venue,
		DisplayName:     s.DisplayName,
		ProductFamily:   s.ProductFamily,
		PositionMode:    s.PositionMode,
		SettlementAsset: s.SettlementAsset,
		ReviewTimezone:  s.ReviewTimezone,
		Status:          string(s.Status),
		CreatedAt:       s.CreatedAt.UTC(),
	}
}
