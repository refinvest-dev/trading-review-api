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
	err := s.scope.Scan(ctx, s.pool, recordExecutionFailure, args, &decision.Terminal, &retryMicros)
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

		var bookPresent bool
		err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS (SELECT 1 FROM trading_books WHERE id=$1)`,
			[]any{lease.BookID}, &bookPresent)
		if err != nil {
			return unavailable(err)
		}
		if !bookPresent {
			return s.lockRetainedFailureControl(ctx, lease)
		}
	}

	if _, err := s.lockLiveExecutionScope(ctx, lease); err != nil {
		return err
	}

	return s.lockExecutionRequest(ctx, lease)
}

func (s *Store) lockRetainedFailureControl(ctx context.Context, lease bookdelete.Lease) error {
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return err
	}

	var valid bool
	err := s.scope.Scan(ctx, s.pool, retainedFailureControl, bookLeaseArguments(lease), &valid)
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

const retainedFailureControl = executionDecisionTime + `
SELECT ` + validRetainedPrimaryCheckpoint + `
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
WHERE ` + bookLeaseIdentity + ` AND r.state IN ('PURGING_PRIMARY','PURGING_OBJECTS')
  AND r.completed_at IS NULL AND r.execution_lease_expires_at>decision.at
  AND ` + bookExecutionCarrier

// DELETION_EXECUTION_V1 uses four bounded delays and fails on the fifth
// dependency error. Deadline failure keeps the count that was already stored.
const recordExecutionFailure = executionDecisionTime + `,
eligible AS (
    SELECT r.id, decision.at AS checked_at, ` + executionDeadline + ` AS deadline,
           NOT (` + beforeExecutionDeadline + `) AS expired,
           r.attempt_count = 4 AS last_attempt,
           (ARRAY[5,10,20,40])[LEAST(r.attempt_count,4)+1] AS retry_seconds
    FROM trading_deletion_requests r CROSS JOIN decision
    WHERE ` + bookLeaseIdentity + ` AND r.execution_lease_expires_at>decision.at AND r.completed_at IS NULL
      AND ` + bookExecutionCarrier + `
      AND (NOT (` + beforeExecutionDeadline + `) OR ($9::boolean AND r.state IN ('CANCELLING_JOBS','PURGING_OBJECTS') AND r.attempt_count<5))
)
UPDATE trading_deletion_requests r
SET state=CASE WHEN eligible.expired OR eligible.last_attempt THEN 'FAILED' ELSE r.state END,
    attempt_count=CASE WHEN eligible.expired THEN r.attempt_count ELSE r.attempt_count+1 END,
    failure_code='DELETION_PARTIALLY_COMPLETED',version=r.version+1,
    updated_at=GREATEST(r.updated_at,eligible.checked_at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN eligible.expired OR eligible.last_attempt THEN 'infinity'
        ELSE LEAST(eligible.deadline,eligible.checked_at + eligible.retry_seconds * interval '1 second') END
FROM eligible WHERE r.id=eligible.id
RETURNING r.state='FAILED',
    CASE WHEN r.state='FAILED' THEN 0 ELSE EXTRACT(epoch FROM r.next_attempt_at-eligible.checked_at)*1000000 END::bigint`
