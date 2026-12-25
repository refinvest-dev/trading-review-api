package application

import (
	"context"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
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
	if !s.ready() {
		return command.Result{}, command.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}

	req, err := parseCreation(cmd)
	if err != nil {
		return command.Result{}, err
	}

	if err := s.authorizeOwner(ctx, req.owner); err != nil {
		return command.Result{}, err
	}

	result, replayed, err := s.findReplay(ctx, req)
	if err != nil || replayed {
		return result, err
	}

	// A preflight miss is advisory. Approval and durable ID allocation are outside the business Tx.
	prepared, err := s.preparePins(ctx, req)
	if err != nil {
		return s.replayPreparedFailure(ctx, req, err)
	}

	allocatedID, err := s.allocateID(ctx)
	if err != nil {
		return s.replayPreparedFailure(ctx, req, err)
	}

	return s.create(ctx, req, prepared, allocatedID, s.now())
}

func (s *Service) ready() bool {
	return s != nil &&
		s.withTx != nil &&
		s.selectPins != nil &&
		s.nextID != nil &&
		s.now != nil &&
		s.authorize != nil &&
		s.probeTimeout > 0
}

// creationRequest is a command whose form was checked. It shares no pointer with the caller.
type creationRequest struct {
	command.Command
	owner    ident.OwnerID
	parentID ident.BookID
}

func parseCreation(cmd command.Command) (creationRequest, error) {
	cmd.DataPolicyVersion = copyString(cmd.DataPolicyVersion)
	cmd.ClientRequestReference = copyString(cmd.ClientRequestReference)

	owner, parentID, err := validate(cmd)
	if err != nil {
		return creationRequest{}, err
	}

	return creationRequest{Command: cmd, owner: owner, parentID: parentID}, nil
}

func (s *Service) authorizeOwner(ctx context.Context, owner ident.OwnerID) error {
	if err := s.authorize(ctx, owner); err != nil {
		return err
	}

	return ctx.Err()
}

// findReplay runs the preflight transaction and returns the stored Session of a key that was already used.
func (s *Service) findReplay(
	ctx context.Context,
	req creationRequest,
) (result command.Result, replayed bool, err error) {
	err = s.withTx(ctx, func(ctx context.Context, store port.ImportCreationStore) error {
		if store == nil {
			return command.ErrUnavailable
		}

		claim, err := store.Lookup(ctx, req.owner, req.Key)
		if err != nil {
			return err
		}

		if _, err := loadParent(ctx, store, req); err != nil {
			return err
		}

		if claim.New {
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

// preparePins selects the pins of the new Session and checks them against the requested policy.
func (s *Service) preparePins(ctx context.Context, req creationRequest) (pinport.PreparedSelection, error) {
	prepared, err := s.selectPins(ctx, copyString(req.DataPolicyVersion))
	if err != nil {
		return pinport.PreparedSelection{}, err
	}

	pins := prepared.Pins()
	if _, err := pinport.NewPreparedSelection(pins, prepared.Origin(), prepared.Archives()); err != nil ||
		(req.DataPolicyVersion != nil && pins.Policy().DataPolicyVersion != *req.DataPolicyVersion) {
		return pinport.PreparedSelection{}, command.ErrIntegrity
	}

	return prepared, ctx.Err()
}

func (s *Service) allocateID(ctx context.Context) (ident.SessionID, error) {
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
	req creationRequest,
	prepared pinport.PreparedSelection,
	allocatedID ident.SessionID,
	createdAt time.Time,
) (command.Result, error) {
	var result command.Result
	err := s.withTx(ctx, func(ctx context.Context, store port.ImportCreationStore) error {
		created, err := createOrReplay(ctx, store, req, prepared, allocatedID, createdAt)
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
	req creationRequest,
	prepared pinport.PreparedSelection,
	allocatedID ident.SessionID,
	createdAt time.Time,
) (command.Result, error) {
	if store == nil {
		return command.Result{}, command.ErrUnavailable
	}

	claim, err := store.AcquireFence(ctx, req.owner, req.Key)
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

	pins := prepared.Pins()
	session, err := domain.New(parent, domain.NewParams{
		ID:                   allocatedID,
		SourceTimezone:       req.SourceTimezone,
		ReviewTimezone:       req.ReviewTimezone,
		DeclaredPositionMode: req.DeclaredPositionMode,
		Policy:               pins.Policy(),
		Versions:             pins.Versions(),
	}, createdAt)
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

	fp := fingerprint(req.Command, pins.Policy().DataPolicyVersion)
	if err := store.Complete(ctx, req.owner, req.Key, allocatedID, fp); err != nil {
		return command.Result{}, err
	}

	return command.Result{SessionID: strconv.FormatInt(int64(allocatedID), 10)}, nil
}

func loadParent(
	ctx context.Context,
	store port.ImportCreationStore,
	req creationRequest,
) (domain.BookParent, error) {
	parent, err := store.LoadParentByBookID(ctx, req.owner, req.parentID)
	if err != nil {
		return domain.BookParent{}, err
	}

	if parent.ID != req.parentID || parent.Owner != req.owner {
		return domain.BookParent{}, command.ErrIntegrity
	}
	if parent.Status != lifecycle.Active {
		return domain.BookParent{}, command.ErrDeleted
	}

	return parent, nil
}
