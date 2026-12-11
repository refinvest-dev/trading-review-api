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
	err := s.scope.Scan(ctx, s.pool, beginPrimaryPurge, bookLeaseArguments(lease),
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

// Replays accept only the exact next version under the original, active token.
// The candidate reads the committed checkpoints after the request and Scope Guard locks.
const beginPrimaryPurge = executionDecisionTime + `,
candidate AS MATERIALIZED (
    SELECT r.id,r.version,r.state,r.execution_lease_expires_at,
           (r.execution_lease_expires_at>decision.at) IS TRUE AS active, ` + beforeExecutionDeadline + ` AS within_deadline,
           decision.at AS checked_at, evidence.ready,
           isfinite(r.requested_at) AND isfinite(r.updated_at) AND evidence.valid AS valid
    FROM trading_deletion_requests r CROSS JOIN decision
    ` + primaryPurgePrerequisites + `
    WHERE ` + bookLeaseBinding + ` AND $6='CANCELLING_JOBS' AND r.completed_at IS NULL
      AND ((r.state='CANCELLING_JOBS' AND r.version=$5) OR
           (r.state='PURGING_PRIMARY' AND r.version=$5+1))
      AND ` + bookExecutionCarrier + `
), entered AS (
    UPDATE trading_deletion_requests r
    SET state='PURGING_PRIMARY',version=r.version+1,updated_at=GREATEST(r.updated_at,c.checked_at)
    FROM candidate c
    WHERE r.id=c.id AND r.version=c.version AND r.state=c.state AND c.state='CANCELLING_JOBS'
      AND c.active AND c.within_deadline AND c.valid AND c.ready
    RETURNING r.version,r.state
)
SELECT COALESCE(entered.version,c.version),COALESCE(entered.state,c.state),
       c.execution_lease_expires_at,c.active,c.within_deadline,c.valid,c.ready
FROM candidate c LEFT JOIN entered ON TRUE`

const primaryPurgePrerequisites = `CROSS JOIN LATERAL (
        SELECT count(*)=2 AS ready,max(c.verified_at) AS latest,
               COALESCE(bool_and(isfinite(c.verified_at)
                   AND c.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,decision.at)),TRUE) AS valid
        FROM trading_deletion_checkpoints c
        WHERE c.request_id=r.id AND c.component IN ('COMPUTE_RUNTIME','TEMPORARY_COPIES')
    ) evidence`
