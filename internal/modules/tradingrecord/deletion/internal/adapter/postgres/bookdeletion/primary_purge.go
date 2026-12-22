package bookdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) BeginPrimaryPurge(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	if lease.Version == math.MaxInt64 {
		return nil, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}
	if _, err := s.lockExecutionScope(ctx, lease); err != nil {
		return nil, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return nil, err
	}

	started := lease
	var active, beforeDeadline, valid, ready bool
	err := s.scope.Scan(ctx, s.pool, s.kind.beginPrimaryPurge, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &active, &beforeDeadline, &valid, &ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return nil, unavailable(err)
	}

	switch {
	case !active:
		return nil, bookdelete.ErrLeaseLost
	case !beforeDeadline && started.Phase == bookdelete.PhasePurgingPrimary:
		return nil, bookdelete.ErrLeaseLost
	case !beforeDeadline:
		return nil, bookdelete.ErrExecutionDeadline
	case !valid || (!ready && started.Phase == bookdelete.PhasePurgingPrimary):
		return nil, bookdelete.ErrIntegrity
	case !ready:
		return nil, nil
	case started.Phase != bookdelete.PhasePurgingPrimary:
		return nil, bookdelete.ErrIntegrity
	}

	return &started, nil
}
