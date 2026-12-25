package application

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

type Service struct {
	withTx    port.BookCreationTx
	nextID    func(context.Context) (ident.BookID, error)
	now       func() time.Time
	authorize func(context.Context, ident.OwnerID) (int64, error)
}

func New(
	withTx port.BookCreationTx,
	nextID func(context.Context) (ident.BookID, error),
	now func() time.Time,
	authorize func(context.Context, ident.OwnerID) (int64, error),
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
	if !s.ready() {
		return command.Result{}, command.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	req, err := parse(cmd)
	if err != nil {
		return command.Result{}, err
	}

	// The authority receipt is obtained outside both business transactions.
	revision, err := s.authorizeOwner(ctx, req.owner)
	if err != nil {
		return command.Result{}, err
	}

	result, replayed, err := s.findReplay(ctx, req, revision)
	if err != nil || replayed {
		return result, err
	}

	// Durable ID allocation and clock selection are outside the business Tx. A preflight miss is not authority.
	allocatedID, err := s.allocateID(ctx)
	if err != nil {
		return command.Result{}, err
	}

	return s.create(ctx, req, revision, allocatedID, s.now())
}

func (s *Service) ready() bool {
	return s != nil && s.withTx != nil && s.nextID != nil && s.now != nil && s.authorize != nil
}

// request is a command whose form was checked.
type request struct {
	command.Command
	owner       ident.OwnerID
	parentID    ident.AccountID
	fingerprint string
}

func parse(cmd command.Command) (request, error) {
	ownerID, err := parseID(cmd.OwnerID)
	if err != nil {
		return request{}, err
	}

	parentID, err := parseID(cmd.AccountID)
	if err != nil {
		return request{}, err
	}

	if !validKey(cmd.Key) ||
		displayname.Validate(cmd.DisplayName) != nil ||
		cmd.ProductFamily != "LINEAR_PERPETUAL" ||
		cmd.PositionMode != "ONE_WAY" ||
		cmd.SettlementAsset != "USDT" ||
		!bookstate.ValidReviewTimezoneText(cmd.ReviewTimezone) {
		return request{}, command.ErrInvalidArgument
	}

	return request{
		Command:     cmd,
		owner:       ident.OwnerID(ownerID),
		parentID:    ident.AccountID(parentID),
		fingerprint: fingerprint(cmd),
	}, nil
}

// authorizeOwner returns the Member revision that both transactions lock again.
func (s *Service) authorizeOwner(ctx context.Context, owner ident.OwnerID) (int64, error) {
	revision, err := s.authorize(ctx, owner)
	if err != nil {
		return 0, err
	}
	if revision <= 0 {
		return 0, command.ErrAuthorityUnavailable
	}

	return revision, ctx.Err()
}

// findReplay runs the preflight transaction. It returns the stored Book of a key that was already used, or
// checks that a new key may create one.
func (s *Service) findReplay(
	ctx context.Context,
	req request,
	revision int64,
) (result command.Result, replayed bool, err error) {
	err = s.withTx(ctx, func(ctx context.Context, store port.BookCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, req.owner, revision); err != nil {
			return err
		}

		claim, err := store.Lookup(ctx, req.owner, req.Key)
		if err != nil {
			return err
		}

		if _, err := loadParent(ctx, store, req); err != nil {
			return err
		}

		if claim.New {
			if !domain.ValidReviewTimezone(req.ReviewTimezone) {
				return command.ErrInvalidTimezone
			}

			return nil
		}

		replayed = true
		result, err = replay(ctx, store, req, claim)
		return err
	})
	if err != nil {
		return command.Result{}, false, err
	}

	return result, replayed, nil
}

func (s *Service) allocateID(ctx context.Context) (ident.BookID, error) {
	allocatedID, err := s.nextID(ctx)
	if err != nil {
		return 0, err
	}
	if allocatedID <= 0 {
		return 0, command.ErrIntegrity
	}

	return allocatedID, nil
}

// create runs the final transaction. A concurrent request may have used the key since the preflight.
func (s *Service) create(
	ctx context.Context,
	req request,
	revision int64,
	allocatedID ident.BookID,
	createdAt time.Time,
) (command.Result, error) {
	var result command.Result
	err := s.withTx(ctx, func(ctx context.Context, store port.BookCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, req.owner, revision); err != nil {
			return err
		}

		created, err := createOrReplay(ctx, store, req, allocatedID, createdAt)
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
	store port.BookCreationStore,
	req request,
	allocatedID ident.BookID,
	createdAt time.Time,
) (command.Result, error) {
	claim, err := store.Claim(ctx, req.owner, req.Key, req.fingerprint)
	if err != nil {
		return command.Result{}, err
	}

	parent, err := loadParent(ctx, store, req)
	if err != nil {
		return command.Result{}, err
	}

	if !claim.New {
		return replay(ctx, store, req, claim)
	}

	newBook, err := domain.New(parent, domain.NewParams{
		ID:              allocatedID,
		DisplayName:     req.DisplayName,
		ProductFamily:   req.ProductFamily,
		PositionMode:    req.PositionMode,
		SettlementAsset: req.SettlementAsset,
		ReviewTimezone:  req.ReviewTimezone,
	}, createdAt)
	if err != nil {
		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}

	storedBook, err := store.Insert(ctx, newBook)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := validateInserted(storedBook, allocatedID, req)
	if err != nil {
		return command.Result{}, err
	}

	if err := store.Complete(ctx, req.owner, req.Key, snapshot.ID); err != nil {
		return command.Result{}, err
	}

	return view(snapshot), nil
}

func validateInserted(storedBook *domain.Book, allocatedID ident.BookID, req request) (bookstate.Snapshot, error) {
	snapshot, err := storedBook.Snapshot()
	if err != nil ||
		snapshot.ID != allocatedID ||
		snapshot.AccountID != req.parentID ||
		snapshot.Owner != req.owner ||
		snapshot.Venue != "BINANCE" ||
		snapshot.DisplayName != req.DisplayName ||
		snapshot.ProductFamily != req.ProductFamily ||
		snapshot.PositionMode != req.PositionMode ||
		snapshot.SettlementAsset != req.SettlementAsset ||
		snapshot.ReviewTimezone != req.ReviewTimezone ||
		snapshot.Status != lifecycle.Active ||
		snapshot.Version != 0 ||
		snapshot.DeletionGeneration != 0 ||
		snapshot.LatestLedgerRevisionID != nil ||
		!snapshot.CreatedAt.Equal(snapshot.UpdatedAt) {
		return bookstate.Snapshot{}, command.ErrIntegrity
	}

	return snapshot, nil
}

func loadParent(ctx context.Context, store port.BookCreationStore, req request) (domain.AccountParent, error) {
	parent, err := store.LoadParentByID(ctx, req.owner, req.parentID)
	if err != nil {
		return domain.AccountParent{}, err
	}

	if parent.ID != req.parentID || parent.Owner != req.owner || parent.Venue != "BINANCE" {
		return domain.AccountParent{}, command.ErrIntegrity
	}
	if parent.Status != lifecycle.Active {
		return domain.AccountParent{}, command.ErrDeleted
	}

	return parent, nil
}

func replay(
	ctx context.Context,
	store port.BookCreationStore,
	req request,
	claim port.BookCreationClaim,
) (command.Result, error) {
	if claim.BookID <= 0 || !validFingerprint(claim.Fingerprint) {
		return command.Result{}, command.ErrIntegrity
	}
	if claim.Fingerprint != req.fingerprint {
		return command.Result{}, command.ErrConflict
	}

	snapshot, err := store.LoadReplayByID(ctx, req.owner, claim.BookID)
	if err != nil {
		return command.Result{}, err
	}

	if snapshot.ValidatePersistedMetadata() != nil ||
		snapshot.ID != claim.BookID ||
		snapshot.Owner != req.owner ||
		snapshot.AccountID != req.parentID ||
		snapshot.Venue != "BINANCE" ||
		snapshot.ReviewTimezone != req.ReviewTimezone {
		return command.Result{}, command.ErrIntegrity
	}
	if snapshot.Status != lifecycle.Active {
		return command.Result{}, command.ErrDeleted
	}

	return view(snapshot), nil
}

func view(s bookstate.Snapshot) command.Result {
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
