package bookdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) BeginCancellation(ctx context.Context, lease bookdelete.Lease) (bookdelete.Lease, error) {
	if lease.Version == math.MaxInt64 {
		return bookdelete.Lease{}, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return bookdelete.Lease{}, err
	}
	if _, err := s.lockExecutionScope(ctx, lease); err != nil {
		return bookdelete.Lease{}, err
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return bookdelete.Lease{}, err
	}

	started := lease
	err := s.scope.Scan(ctx, s.pool, s.kind.beginCancellation, bookLeaseArguments(lease), &started.Version, &started.Phase, &started.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.resolveCancellation(ctx, lease)
	}
	if err != nil {
		return bookdelete.Lease{}, unavailable(err)
	}
	return started, nil
}

// Resolve a repeated start using the original token and both versions. The
// request and its scope are still locked, including after a lost commit reply.
func (s *Store) resolveCancellation(ctx context.Context, lease bookdelete.Lease) (bookdelete.Lease, error) {
	started := lease
	var active, beforeDeadline bool
	err := s.scope.Scan(ctx, s.pool, s.kind.readCancellation, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &active, &beforeDeadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.Lease{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return bookdelete.Lease{}, unavailable(err)
	}

	switch {
	case !active:
		return bookdelete.Lease{}, bookdelete.ErrLeaseLost
	case !beforeDeadline:
		return bookdelete.Lease{}, bookdelete.ErrExecutionDeadline
	case started.Phase != bookdelete.PhaseCancellingJobs:
		return bookdelete.Lease{}, bookdelete.ErrLeaseLost
	}
	return started, nil
}
