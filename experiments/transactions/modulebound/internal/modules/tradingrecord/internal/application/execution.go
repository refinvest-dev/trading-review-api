package application

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/port"
)

type ExecutionService struct {
	store   port.ExecutionStore
	control c.Control
}

func NewExecution(store port.ExecutionStore, control c.Control) *ExecutionService {
	return &ExecutionService{store: store, control: control}
}

func validInput(in c.Input) bool {
	return in.Session != "" && in.Artifacts[0].ID != "" && in.Artifacts[1].ID != "" && in.Artifacts[0].ID != in.Artifacts[1].ID
}

func (s *ExecutionService) book(ctx context.Context, in c.Input) error {
	if !validInput(in) {
		return c.ErrInputUnavailable
	}

	f, err := s.store.Lock(ctx, in.Target)
	if err != nil {
		return err
	}

	if f.Owner != in.Target.Actor {
		return c.ErrDenied
	}
	if f.AccountBlocked || f.BookBlocked {
		return c.ErrBlocked
	}
	if f.Generation != in.BookGeneration {
		return c.ErrStale
	}

	return nil
}

func (s *ExecutionService) inputs(ctx context.Context, in c.Input, requireAvailable bool) (port.InputState, error) {
	var state port.InputState
	if err := s.book(ctx, in); err != nil {
		return state, err
	}

	state, err := s.store.LockInputs(ctx, in)
	if err != nil {
		return state, err
	}

	if state.Blocked {
		return state, c.ErrBlocked
	}
	if state.Generation != in.SessionGeneration {
		return state, c.ErrStale
	}

	if requireAvailable {
		for i, current := range state.Artifacts {
			if !current.Available || current.Generation != in.Artifacts[i].Generation {
				return state, c.ErrInputUnavailable
			}
		}
	}

	return state, nil
}

func (s *ExecutionService) CreateSession(ctx context.Context, in c.Input) error {
	if err := s.book(ctx, in); err != nil {
		return err
	}

	if in.SessionGeneration != 0 || in.Artifacts[0].Generation != 0 || in.Artifacts[1].Generation != 0 {
		return c.ErrStale
	}

	return s.store.CreateSession(ctx, in)
}

func (s *ExecutionService) Admit(ctx context.Context, in c.Input, run string) error {
	state, err := s.inputs(ctx, in, true)
	if err != nil {
		return err
	}

	if state.ActiveRun != "" {
		return c.ErrActiveRun
	}

	return s.store.Admit(ctx, in, run)
}

func (s *ExecutionService) Grant(ctx context.Context, in c.Input, id string) error {
	if _, err := s.inputs(ctx, in, true); err != nil {
		return err
	}

	return s.store.Grant(ctx, in, id)
}

func (s *ExecutionService) DeleteArtifact(ctx context.Context, in c.Input, id string) error {
	if _, err := s.inputs(ctx, in, false); err != nil {
		return err
	}

	if id != in.Artifacts[0].ID && id != in.Artifacts[1].ID {
		return c.ErrDenied
	}

	return s.store.DeleteArtifact(ctx, in, id)
}

func (s *ExecutionService) InvalidateSession(ctx context.Context, in c.Input) error {
	if _, err := s.inputs(ctx, in, false); err != nil {
		return err
	}

	return s.store.InvalidateSession(ctx, in)
}

func (s *ExecutionService) Claim(ctx context.Context, owner string) (c.Ticket, bool, error) {
	if owner == "" {
		return c.Ticket{}, false, c.ErrDenied
	}
	// Claim is queue-only. The caller commits it before entering execution.
	return s.store.Claim(ctx, owner)
}

func (s *ExecutionService) Finish(ctx context.Context, ticket c.Ticket) error {
	// Resolve immutable identity before locking; never choose lock scope from an untrusted ticket.
	in, err := s.store.LoadInput(ctx, ticket.Run)
	if err != nil {
		return err
	}

	if in != ticket.Input {
		return c.ErrTicketMismatch
	}

	state, err := s.inputs(ctx, in, true)
	if err != nil {
		return err
	}

	if state.ActiveRun != ticket.Run {
		return c.ErrLeaseLost
	}

	return s.store.Finish(ctx, ticket)
}

func (s *ExecutionService) SnapshotDeletion(ctx context.Context, t c.Target, request string) error {
	if err := s.control.RequireDeletion(ctx, t, request); err != nil {
		return err
	}

	return s.store.SnapshotInputs(ctx, t, request)
}
