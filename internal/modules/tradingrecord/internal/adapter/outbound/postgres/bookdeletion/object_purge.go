package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (s *Store) BeginObjectPurge(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	if lease.Version == math.MaxInt64 {
		return nil, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return nil, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return nil, unavailable(err)
	}

	// After PRIMARY_DATA the Book row is gone. Mutation is confined to its
	// original request and checkpoint, with the retained tombstone as authority.
	if err := s.lockRetainedExecutionRequest(ctx, lease); err != nil {
		return nil, err
	}
	if _, err := s.readObjectPurgeEntry(ctx, lease); err != nil {
		return nil, err
	}

	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPrimaryMaterialAbsent(ctx, lease.RequestID, rows); err != nil {
		return nil, err
	}
	var covered bool
	err = s.scope.Scan(ctx, s.pool, retainedDerivedEvidence, []any{lease.RequestID}, &covered)
	if err != nil {
		return nil, unavailable(err)
	}
	if !covered {
		return nil, bookdelete.ErrIntegrity
	}

	// Re-read the lease after checking the retained rows, including on replay.
	started, err := s.readObjectPurgeEntry(ctx, lease)
	if err != nil {
		return nil, err
	}
	if started.Phase == bookdelete.PhasePurgingObjects {
		return &started, nil
	}

	return s.recordObjectPurgeEntry(ctx, lease)
}

func (s *Store) readObjectPurgeEntry(ctx context.Context, lease bookdelete.Lease) (bookdelete.Lease, error) {
	started := lease
	var beforeDeadline, valid bool
	err := s.scope.Scan(ctx, s.pool, readObjectPurgeEntry, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &beforeDeadline, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return bookdelete.Lease{}, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return bookdelete.Lease{}, unavailable(err)
	}
	if !valid {
		return bookdelete.Lease{}, bookdelete.ErrIntegrity
	}
	if !beforeDeadline {
		if started.Phase == bookdelete.PhasePurgingObjects {
			return bookdelete.Lease{}, bookdelete.ErrLeaseLost
		}
		return bookdelete.Lease{}, bookdelete.ErrExecutionDeadline
	}

	return started, nil
}

func (s *Store) recordObjectPurgeEntry(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	started := lease
	var checkedAt time.Time
	err := s.scope.Scan(ctx, s.pool, beginObjectPurge, bookLeaseArguments(lease),
		&started.Version, &started.Phase, &started.ExpiresAt, &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.readObjectPurgeEntry(ctx, lease); err != nil {
			return nil, err
		}
		return nil, bookdelete.ErrIntegrity
	}
	if err != nil {
		return nil, unavailable(err)
	}

	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'DERIVED_RESULTS',$2)`, lease.RequestID, checkedAt)
	if err != nil {
		return nil, unavailable(err)
	}
	if inserted != 1 {
		return nil, bookdelete.ErrIntegrity
	}

	return &started, nil
}

const joinPrimaryCheckpoint = `
LEFT JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'`

const validRetainedPrimaryCheckpoint = `
isfinite(r.requested_at) AND isfinite(r.updated_at) AND evidence.ready AND evidence.valid
AND p.request_id IS NOT NULL AND isfinite(p.verified_at)
AND p.verified_at BETWEEN evidence.latest AND LEAST(r.updated_at,decision.at)
AND NOT EXISTS (SELECT 1 FROM trading_books b WHERE b.id=r.target_id)`

const readObjectPurgeEntry = executionDecisionTime + `
SELECT r.version,r.state,r.execution_lease_expires_at,` + beforeExecutionDeadline + `,
       (` + validRetainedPrimaryCheckpoint + `) AND
       CASE WHEN r.state='PURGING_PRIMARY' THEN d.request_id IS NULL
            ELSE d.request_id IS NOT NULL AND isfinite(d.verified_at)
                 AND d.verified_at BETWEEN p.verified_at AND LEAST(r.updated_at,decision.at) END
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
LEFT JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
WHERE ` + bookLeaseBinding + ` AND $6='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at
  AND ((r.state='PURGING_PRIMARY' AND r.version=$5) OR (r.state='PURGING_OBJECTS' AND r.version=$5+1))
  AND ` + bookExecutionCarrier

const beginObjectPurge = executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='PURGING_OBJECTS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + bookExecutionCarrier + `
RETURNING r.version,r.state,r.execution_lease_expires_at,decision.at`
