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
	err := s.scope.Scan(ctx, s.pool, beginCancellation, bookLeaseArguments(lease), &started.Version, &started.Phase, &started.ExpiresAt)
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
	err := s.scope.Scan(ctx, s.pool, readCancellation, bookLeaseArguments(lease),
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

// Keep the 24-hour live purge deadline anchored to the original request time.
// These statements run after the parent, Book and request locks are held.
const executionDecisionTime = `WITH decision AS MATERIALIZED (SELECT clock_timestamp() AS at)`
const executionDeadline = `r.requested_at + interval '24 hours'`
const beforeExecutionDeadline = executionDeadline + ` > decision.at`

const beginCancellation = executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='CANCELLING_JOBS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision
WHERE ` + bookLeaseIdentity + ` AND r.state='REQUESTED' AND r.completed_at IS NULL
  AND ` + bookExecutionCarrier + `
  AND r.execution_lease_expires_at > decision.at AND ` + beforeExecutionDeadline + `
RETURNING r.version,r.state,r.execution_lease_expires_at`

const readCancellation = executionDecisionTime + `
SELECT r.version,r.state,r.execution_lease_expires_at,r.execution_lease_expires_at>decision.at,` + beforeExecutionDeadline + `
FROM trading_deletion_requests r CROSS JOIN decision
WHERE ` + bookLeaseBinding + ` AND $6='REQUESTED' AND r.completed_at IS NULL
  AND ((r.state='REQUESTED' AND r.version=$5) OR
       (r.state='CANCELLING_JOBS' AND r.version=$5+1))
  AND ` + bookExecutionCarrier
