package account

import (
	"context"
	"errors"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	domainaccount "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/displayname"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type Service struct {
	run       persistence.AccountCreationTx
	nextID    func(context.Context) (domainaccount.ID, error)
	now       func() time.Time
	authorize func(context.Context, domainaccount.OwnerID) error
}

func New(run persistence.AccountCreationTx, nextID func(context.Context) (domainaccount.ID, error), now func() time.Time,
	authorize func(context.Context, domainaccount.OwnerID) error) (*Service, error) {
	if run == nil || nextID == nil || now == nil || authorize == nil {
		return nil, command.ErrUnavailable
	}
	return &Service{run: run, nextID: nextID, now: now, authorize: authorize}, nil
}

func (s *Service) Execute(ctx context.Context, c command.Command) (command.Result, error) {
	if s == nil || s.run == nil || s.nextID == nil || s.now == nil || s.authorize == nil {
		return command.Result{}, command.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	id, err := strconv.ParseInt(c.OwnerID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != c.OwnerID || c.Venue != "BINANCE" ||
		!validKey(c.Key) || displayname.Validate(c.DisplayName) != nil {
		return command.Result{}, command.ErrInvalidArgument
	}
	owner := domainaccount.OwnerID(id)
	// Authority is checked on every invocation, including committed replay, outside the DB Tx.
	// The callback must enforce the agreed authority policy; this does not solve remote revocation races.
	if err := s.authorize(ctx, owner); err != nil {
		return command.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	fp := fingerprint(c.Venue, c.DisplayName)
	var result command.Result
	var replayed bool
	err = s.run(ctx, func(ctx context.Context, store persistence.AccountCreationStore) error {
		claim, err := store.Lookup(ctx, owner, c.Key)
		if err != nil || claim.New {
			return err
		}
		replayed = true
		result, err = replay(ctx, store, owner, claim, fp)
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
	allocated, err := s.nextID(ctx)
	if err != nil {
		return command.Result{}, err
	}
	if allocated <= 0 {
		return command.Result{}, command.ErrIntegrity
	}
	candidate, err := domainaccount.New(domainaccount.NewParams{ID: allocated, Owner: owner, Venue: c.Venue, DisplayName: c.DisplayName}, s.now())
	if err != nil {
		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}
	err = s.run(ctx, func(ctx context.Context, store persistence.AccountCreationStore) error {
		claim, err := store.Claim(ctx, owner, c.Key, fp)
		if err != nil {
			return err
		}
		if !claim.New {
			result, err = replay(ctx, store, owner, claim, fp)
			return err
		}
		saved, err := store.Insert(ctx, candidate)
		if err != nil {
			return err
		}
		snapshot, err := saved.Snapshot()
		if err != nil || snapshot.ID != allocated || snapshot.Owner != owner || snapshot.Venue != c.Venue ||
			snapshot.DisplayName != c.DisplayName || snapshot.Status != domainaccount.Active || snapshot.DeletionGeneration != 0 || snapshot.Version != 0 {
			return command.ErrIntegrity
		}
		if err := store.Complete(ctx, owner, c.Key, snapshot.ID); err != nil {
			return err
		}
		result = view(snapshot)
		return nil
	})
	if err != nil {
		return command.Result{}, err
	}
	return result, nil
}

func replay(ctx context.Context, store persistence.AccountCreationStore, owner domainaccount.OwnerID,
	claim persistence.AccountCreationClaim, fp string) (command.Result, error) {
	if claim.AccountID <= 0 {
		return command.Result{}, command.ErrIntegrity
	}
	aggregate, err := store.LoadByID(ctx, owner, claim.AccountID)
	if err != nil {
		return command.Result{}, err
	}
	snapshot, err := aggregate.Snapshot()
	if err != nil || snapshot.ID != claim.AccountID || snapshot.Owner != owner {
		return command.Result{}, command.ErrIntegrity
	}
	scope := domainaccount.Scope{ID: snapshot.ID, Owner: snapshot.Owner, Venue: snapshot.Venue, Status: snapshot.Status, Generation: snapshot.DeletionGeneration}
	if err := scope.RequireRead(owner); err != nil {
		if errors.Is(err, domainaccount.ErrDeleted) {
			return command.Result{}, command.ErrDeleted
		}
		return command.Result{}, errors.Join(command.ErrIntegrity, err)
	}
	// Current Guard takes precedence over semantic replay/conflict for an existing result.
	if claim.Fingerprint != fp {
		return command.Result{}, command.ErrConflict
	}
	return view(snapshot), nil
}

func view(s domainaccount.Snapshot) command.Result {
	return command.Result{ID: strconv.FormatInt(int64(s.ID), 10), Venue: s.Venue, DisplayName: s.DisplayName,
		Status: string(s.Status), CreatedAt: s.CreatedAt}
}
