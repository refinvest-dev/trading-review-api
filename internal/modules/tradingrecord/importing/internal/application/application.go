package application

import (
	"context"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

type Service struct {
	withTx       port.ImportCreationTx
	selectPins   pinport.Prepare
	nextID       func(context.Context) (ident.SessionID, error)
	now          func() time.Time
	authorize    func(context.Context, ident.OwnerID) error
	probeTimeout time.Duration
}

func New(
	withTx port.ImportCreationTx,
	selectPins pinport.Prepare,
	nextID func(context.Context) (ident.SessionID, error),
	now func() time.Time,
	authorize func(context.Context, ident.OwnerID) error,
	probeTimeout time.Duration,
) (*Service, error) {
	if withTx == nil || selectPins == nil || nextID == nil || now == nil || authorize == nil || probeTimeout <= 0 {
		return nil, command.ErrUnavailable
	}

	return &Service{
		withTx:       withTx,
		selectPins:   selectPins,
		nextID:       nextID,
		now:          now,
		authorize:    authorize,
		probeTimeout: probeTimeout,
	}, nil
}

func (s *Service) Execute(ctx context.Context, cmd command.Command) (command.Result, error) {
	if s == nil ||
		s.withTx == nil ||
		s.selectPins == nil ||
		s.nextID == nil ||
		s.now == nil ||
		s.authorize == nil || s.probeTimeout <= 0 {
		return command.Result{}, command.ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	cmd.DataPolicyVersion = copyString(cmd.DataPolicyVersion)
	cmd.ClientRequestReference = copyString(cmd.ClientRequestReference)
	owner, parentID, err := validate(cmd)
	if err != nil {
		return command.Result{}, err
	}

	if err := s.authorize(ctx, owner); err != nil {
		return command.Result{}, err
	}

	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	var result command.Result
	var replayed bool
	err = s.withTx(ctx, func(ctx context.Context, store port.ImportCreationStore) error {
		if store == nil {
			return command.ErrUnavailable
		}

		claim, err := store.Lookup(ctx, owner, cmd.Key)
		if err != nil {
			return err
		}

		if err := parentGuard(ctx, store, owner, parentID); err != nil {
			return err
		}

		if claim.New {
			return nil
		}

		replayed = true
		result, err = replay(ctx, store, owner, parentID, cmd, claim)
		return err
	})
	if err != nil {
		return command.Result{}, err
	}

	if replayed {
		return result, nil
	}

	// A preflight miss is advisory. Approval and durable ID allocation are outside the business Tx.
	prepared, err := s.selectPins(ctx, copyString(cmd.DataPolicyVersion))
	if err != nil {
		return s.replayPreparedFailure(ctx, owner, parentID, cmd, err)
	}
	pins := prepared.Pins()
	if _, err := pinport.NewPreparedSelection(pins, prepared.Origin(), prepared.Archives()); err != nil ||
		(cmd.DataPolicyVersion != nil && pins.Policy().DataPolicyVersion != *cmd.DataPolicyVersion) {
		return s.replayPreparedFailure(ctx, owner, parentID, cmd, command.ErrIntegrity)
	}
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	id, err := s.nextID(ctx)
	if err != nil {
		return s.replayPreparedFailure(ctx, owner, parentID, cmd, err)
	}
	if id <= 0 {
		return s.replayPreparedFailure(ctx, owner, parentID, cmd, command.ErrIntegrity)
	}

	at := s.now()

	err = s.withTx(ctx, func(ctx context.Context, store port.ImportCreationStore) error {
		created, err := createOrReplay(ctx, store, owner, parentID, cmd, id, prepared, at)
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
	store port.ImportCreationStore,
	owner ident.OwnerID,
	parentID ident.BookID,
	cmd command.Command,
	id ident.SessionID,
	prepared pinport.PreparedSelection,
	at time.Time,
) (command.Result, error) {
	if store == nil {
		return command.Result{}, command.ErrUnavailable
	}

	claim, err := store.AcquireFence(ctx, owner, cmd.Key)
	if err != nil {
		return command.Result{}, err
	}

	parent, err := store.LoadParentByBookID(ctx, owner, parentID)
	if err != nil {
		return command.Result{}, err
	}

	if err := validParent(parent, owner, parentID); err != nil {
		return command.Result{}, err
	}

	if !claim.New {
		return replay(ctx, store, owner, parentID, cmd, claim)
	}

	pins := prepared.Pins()
	session, err := importing.New(parent, importing.NewParams{
		ID:                   id,
		SourceTimezone:       cmd.SourceTimezone,
		ReviewTimezone:       cmd.ReviewTimezone,
		DeclaredPositionMode: cmd.DeclaredPositionMode,
		Policy:               pins.Policy(),
		Versions:             pins.Versions(),
	}, at)
	if err != nil {
		// Caller input was validated; failures here concern supplied identity/pins/time/parent.
		return command.Result{}, command.ErrIntegrity
	}

	saved, err := store.Insert(ctx, session, prepared)
	if err != nil {
		return command.Result{}, err
	}

	if err := validateInserted(saved, session, prepared); err != nil {
		return command.Result{}, err
	}

	fp := fingerprint(cmd, pins.Policy().DataPolicyVersion)
	if err := store.Complete(ctx, owner, cmd.Key, id, fp); err != nil {
		return command.Result{}, err
	}

	return command.Result{SessionID: strconv.FormatInt(int64(id), 10)}, nil
}

func parentGuard(
	ctx context.Context,
	store port.ImportCreationStore,
	owner ident.OwnerID,
	id ident.BookID,
) error {
	parent, err := store.LoadParentByBookID(ctx, owner, id)
	if err != nil {
		return err
	}

	return validParent(parent, owner, id)
}

func validParent(parent *book.Book, owner ident.OwnerID, id ident.BookID) error {
	state, err := parent.Snapshot()
	if err != nil || state.ID != id || state.Owner != owner {
		return command.ErrIntegrity
	}
	if state.Status != lifecycle.Active {
		return command.ErrDeleted
	}

	return nil
}
