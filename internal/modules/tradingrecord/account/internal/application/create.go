package application

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

type Service struct {
	withTx    port.AccountCreationTx
	nextID    func(context.Context) (ident.AccountID, error)
	now       func() time.Time
	authorize func(context.Context, ident.OwnerID) (int64, error)
}

func New(
	withTx port.AccountCreationTx,
	nextID func(context.Context) (ident.AccountID, error),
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
	if s == nil || s.withTx == nil || s.nextID == nil || s.now == nil || s.authorize == nil {
		return command.Result{}, command.ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	ownerID, err := strconv.ParseInt(cmd.OwnerID, 10, 64)
	if err != nil ||
		ownerID <= 0 ||
		strconv.FormatInt(ownerID, 10) != cmd.OwnerID ||
		cmd.Venue != "BINANCE" ||
		!command.ValidKey(cmd.Key) ||
		displayname.Validate(cmd.DisplayName) != nil {
		return command.Result{}, command.ErrInvalidArgument
	}

	owner := ident.OwnerID(ownerID)
	// The verified authority receipt is obtained before either business transaction.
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

	requestFingerprint := fingerprint(cmd.Venue, cmd.DisplayName)
	var result command.Result
	var replayed bool
	err = s.withTx(ctx, func(ctx context.Context, store port.AccountCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, owner, revision); err != nil {
			return err
		}

		claim, err := store.Lookup(ctx, owner, cmd.Key)
		if err != nil || claim.New {
			return err
		}

		replayed = true
		result, err = replay(ctx, store, owner, claim, requestFingerprint)
		return err
	})
	if err != nil {
		return command.Result{}, err
	}

	if replayed {
		return result, nil
	}

	// A miss is advisory only. Allocate outside the business Tx, then re-claim under its unique fence.
	// Losing a creation race can burn an ID; unused allocations are never reused.
	allocatedID, err := s.nextID(ctx)
	if err != nil {
		return command.Result{}, err
	}

	if allocatedID <= 0 {
		return command.Result{}, command.ErrIntegrity
	}

	newAccount, err := account.New(account.NewParams{
		ID:          allocatedID,
		Owner:       owner,
		Venue:       cmd.Venue,
		DisplayName: cmd.DisplayName,
	}, s.now())
	if err != nil {
		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}

	err = s.withTx(ctx, func(ctx context.Context, store port.AccountCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, owner, revision); err != nil {
			return err
		}

		created, err := createOrReplay(ctx, store, owner, cmd, newAccount, allocatedID, requestFingerprint)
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
	store port.AccountCreationStore,
	owner ident.OwnerID,
	cmd command.Command,
	newAccount *account.Account,
	allocatedID ident.AccountID,
	requestFingerprint string,
) (command.Result, error) {
	claim, err := store.Claim(ctx, owner, cmd.Key, requestFingerprint)
	if err != nil {
		return command.Result{}, err
	}

	if !claim.New {
		return replay(ctx, store, owner, claim, requestFingerprint)
	}

	storedAccount, err := store.Insert(ctx, newAccount)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := validateInserted(storedAccount, allocatedID, owner, cmd)
	if err != nil {
		return command.Result{}, err
	}

	if err := store.Complete(ctx, owner, cmd.Key, snapshot.ID); err != nil {
		return command.Result{}, err
	}

	return view(snapshot), nil
}

func validateInserted(
	storedAccount *account.Account,
	allocatedID ident.AccountID,
	owner ident.OwnerID,
	cmd command.Command,
) (accountstate.Snapshot, error) {
	snapshot, err := storedAccount.Snapshot()
	if err != nil ||
		snapshot.ID != allocatedID ||
		snapshot.Owner != owner ||
		snapshot.Venue != cmd.Venue ||
		snapshot.DisplayName != cmd.DisplayName ||
		snapshot.Status != lifecycle.Active ||
		snapshot.DeletionGeneration != 0 ||
		snapshot.Version != 0 {
		return accountstate.Snapshot{}, command.ErrIntegrity
	}

	return snapshot, nil
}

func replay(
	ctx context.Context,
	store port.AccountCreationStore,
	owner ident.OwnerID,
	claim port.AccountCreationClaim,
	requestFingerprint string,
) (command.Result, error) {
	if claim.AccountID <= 0 {
		return command.Result{}, command.ErrIntegrity
	}

	existingAccount, err := store.LoadByID(ctx, owner, claim.AccountID)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := existingAccount.Snapshot()
	if err != nil || snapshot.ID != claim.AccountID || snapshot.Owner != owner {
		return command.Result{}, command.ErrIntegrity
	}

	scope := accountstate.Scope{
		ID:         snapshot.ID,
		Owner:      snapshot.Owner,
		Venue:      snapshot.Venue,
		Status:     snapshot.Status,
		Generation: snapshot.DeletionGeneration,
	}
	if err := scope.RequireRead(owner); err != nil {
		if errors.Is(err, lifecycle.ErrDeleted) {
			return command.Result{}, command.ErrDeleted
		}

		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}
	// Current Guard takes precedence over semantic replay/conflict for an existing result.
	if claim.Fingerprint != requestFingerprint {
		return command.Result{}, command.ErrConflict
	}

	return view(snapshot), nil
}

func view(s accountstate.Snapshot) command.Result {
	return command.Result{
		ID:          strconv.FormatInt(int64(s.ID), 10),
		Venue:       s.Venue,
		DisplayName: s.DisplayName,
		Status:      string(s.Status),
		CreatedAt:   s.CreatedAt,
	}
}
