package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) RecordFailure(ctx context.Context, lease bookdelete.Lease, kind bookdelete.ExecutionFailureKind) (bookdelete.FailureDecision, error) {
	var decision bookdelete.FailureDecision
	if lease.Version == math.MaxInt64 {
		return decision, bookdelete.ErrIntegrity
	}
	if kind != bookdelete.DeadlineFailure && kind != bookdelete.DependencyFailure {
		return decision, bookdelete.ErrInvalidArgument
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return decision, err
	}
	if err := s.lockFailureScope(ctx, lease, kind); err != nil {
		return decision, err
	}

	var retryMicros int64
	args := append(bookLeaseArguments(lease), kind == bookdelete.DependencyFailure)
	err := s.scope.Scan(ctx, s.pool, s.kind.recordFailure, args, &decision.Terminal, &retryMicros)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.FailureDecision{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return bookdelete.FailureDecision{}, unavailable(err)
	}
	decision.RetryAfter = time.Duration(retryMicros) * time.Microsecond
	return decision, nil
}

func (s *Store) lockFailureScope(ctx context.Context, lease bookdelete.Lease, kind bookdelete.ExecutionFailureKind) error {
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return err
	}

	if lease.Phase == bookdelete.PhasePurgingObjects ||
		(kind == bookdelete.DeadlineFailure && lease.Phase == bookdelete.PhasePurgingPrimary) {
		if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
			return unavailable(err)
		}

		present, err := s.rootPresent(ctx, lease)
		if err != nil {
			return err
		}
		if !present {
			return s.lockRetainedFailureControl(ctx, lease)
		}
	}

	if _, err := s.kind.lockLive(ctx, s, lease); err != nil {
		return err
	}

	return s.lockExecutionRequest(ctx, lease)
}

func (s *Store) lockRetainedFailureControl(ctx context.Context, lease bookdelete.Lease) error {
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return err
	}

	var valid bool
	err := s.scope.Scan(ctx, s.pool, s.kind.retainedFailure, bookLeaseArguments(lease), &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.ErrLeaseLost
	}
	if err != nil {
		return unavailable(err)
	}
	if !valid {
		return bookdelete.ErrExecutionControl
	}

	return nil
}
