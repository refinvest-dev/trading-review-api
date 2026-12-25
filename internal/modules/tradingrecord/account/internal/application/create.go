package application

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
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

	// The verified authority receipt is obtained before either business transaction.
	revision, err := s.authorizeOwner(ctx, req.owner)
	if err != nil {
		return command.Result{}, err
	}

	result, replayed, err := s.findReplay(ctx, req, revision)
	if err != nil || replayed {
		return result, err
	}

	// A miss is advisory only. Allocate outside the business Tx, then re-claim under its unique fence.
	// Losing a creation race can burn an ID; unused allocations are never reused.
	allocatedID, err := s.allocateID(ctx)
	if err != nil {
		return command.Result{}, err
	}

	newAccount, err := buildAccount(req, allocatedID, s.now())
	if err != nil {
		return command.Result{}, err
	}

	return s.create(ctx, req, revision, allocatedID, newAccount)
}

func (s *Service) ready() bool {
	return s != nil && s.withTx != nil && s.nextID != nil && s.now != nil && s.authorize != nil
}

// request is a command whose form was checked.
type request struct {
	command.Command
	owner       ident.OwnerID
	fingerprint string
}

func parse(cmd command.Command) (request, error) {
	ownerID, err := strconv.ParseInt(cmd.OwnerID, 10, 64)
	if err != nil ||
		ownerID <= 0 ||
		strconv.FormatInt(ownerID, 10) != cmd.OwnerID ||
		cmd.Venue != "BINANCE" ||
		!command.ValidKey(cmd.Key) ||
		displayname.Validate(cmd.DisplayName) != nil {
		return request{}, command.ErrInvalidArgument
	}

	return request{
		Command:     cmd,
		owner:       ident.OwnerID(ownerID),
		fingerprint: fingerprint(cmd.Venue, cmd.DisplayName),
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

// findReplay runs the preflight transaction and returns the stored Account of a key that was already used.
func (s *Service) findReplay(
	ctx context.Context,
	req request,
	revision int64,
) (result command.Result, replayed bool, err error) {
	err = s.withTx(ctx, func(ctx context.Context, store port.AccountCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, req.owner, revision); err != nil {
			return err
		}

		claim, err := store.Lookup(ctx, req.owner, req.Key)
		if err != nil || claim.New {
			return err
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

func (s *Service) allocateID(ctx context.Context) (ident.AccountID, error) {
	allocatedID, err := s.nextID(ctx)
	if err != nil {
		return 0, err
	}
	if allocatedID <= 0 {
		return 0, command.ErrIntegrity
	}

	return allocatedID, nil
}

func buildAccount(req request, allocatedID ident.AccountID, createdAt time.Time) (*domain.Account, error) {
	newAccount, err := domain.New(domain.NewParams{
		ID:          allocatedID,
		Owner:       req.owner,
		Venue:       req.Venue,
		DisplayName: req.DisplayName,
	}, createdAt)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return newAccount, nil
}

// create runs the final transaction. A concurrent request may have used the key since the preflight.
func (s *Service) create(
	ctx context.Context,
	req request,
	revision int64,
	allocatedID ident.AccountID,
	newAccount *domain.Account,
) (command.Result, error) {
	var result command.Result
	err := s.withTx(ctx, func(ctx context.Context, store port.AccountCreationStore) error {
		if err := store.LockOwnerAuthority(ctx, req.owner, revision); err != nil {
			return err
		}

		created, err := createOrReplay(ctx, store, req, allocatedID, newAccount)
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
	req request,
	allocatedID ident.AccountID,
	newAccount *domain.Account,
) (command.Result, error) {
	claim, err := store.Claim(ctx, req.owner, req.Key, req.fingerprint)
	if err != nil {
		return command.Result{}, err
	}

	if !claim.New {
		return replay(ctx, store, req, claim)
	}

	storedAccount, err := store.Insert(ctx, newAccount)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := validateInserted(storedAccount, allocatedID, req)
	if err != nil {
		return command.Result{}, err
	}

	if err := store.Complete(ctx, req.owner, req.Key, snapshot.ID); err != nil {
		return command.Result{}, err
	}

	return view(snapshot), nil
}

func validateInserted(
	storedAccount *domain.Account,
	allocatedID ident.AccountID,
	req request,
) (accountstate.Snapshot, error) {
	snapshot, err := storedAccount.Snapshot()
	if err != nil ||
		snapshot.ID != allocatedID ||
		snapshot.Owner != req.owner ||
		snapshot.Venue != req.Venue ||
		snapshot.DisplayName != req.DisplayName ||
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
	req request,
	claim port.AccountCreationClaim,
) (command.Result, error) {
	if claim.AccountID <= 0 {
		return command.Result{}, command.ErrIntegrity
	}

	existingAccount, err := store.LoadByID(ctx, req.owner, claim.AccountID)
	if err != nil {
		return command.Result{}, err
	}

	snapshot, err := existingAccount.Snapshot()
	if err != nil || snapshot.ID != claim.AccountID || snapshot.Owner != req.owner {
		return command.Result{}, command.ErrIntegrity
	}

	scope := accountstate.Scope{
		ID:         snapshot.ID,
		Owner:      snapshot.Owner,
		Venue:      snapshot.Venue,
		Status:     snapshot.Status,
		Generation: snapshot.DeletionGeneration,
	}
	if err := scope.RequireRead(req.owner); err != nil {
		if errors.Is(err, lifecycle.ErrDeleted) {
			return command.Result{}, command.ErrDeleted
		}

		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}
	// Current Guard takes precedence over semantic replay/conflict for an existing result.
	if claim.Fingerprint != req.fingerprint {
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
