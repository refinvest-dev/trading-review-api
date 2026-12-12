package bookdeletion

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func (s *Store) PurgePrimary(ctx context.Context, lease bookdelete.Lease) (bookdelete.PrimaryPurgeResult, error) {
	const unconfirmed = bookdelete.PrimaryPurgeUnconfirmed
	if lease.Version == math.MaxInt64 {
		return unconfirmed, bookdelete.ErrIntegrity
	}
	if err := s.requireReadCommitted(ctx); err != nil {
		return unconfirmed, err
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return unconfirmed, unavailable(err)
	}
	if err := s.lockExecutionControl(ctx, lease); err != nil {
		return unconfirmed, err
	}

	// Inspect presence under the shared control. Fresh removals then lock the
	// Account and Book. Replays can continue with the retained rows alone.
	var bookPresent bool
	err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS (SELECT 1 FROM trading_books WHERE id=$1)`,
		[]any{lease.BookID}, &bookPresent)
	if err != nil {
		return unconfirmed, unavailable(err)
	}

	var parentID account.ID
	if bookPresent {
		parentID, err = s.lockLiveExecutionScope(ctx, lease)
		if err != nil {
			return unconfirmed, err
		}
	}
	if err := s.lockExecutionRequest(ctx, lease); err != nil {
		return unconfirmed, err
	}

	recorded, err := s.checkPrimaryPurge(ctx, lease)
	if err != nil {
		return unconfirmed, err
	}
	// The root's absence and the checkpoint must have committed together.
	if recorded == bookPresent {
		return unconfirmed, bookdelete.ErrIntegrity
	}

	if bookPresent {
		if err := s.requirePrimaryPurgeEvidence(ctx, lease, parentID); err != nil {
			return unconfirmed, err
		}
	}
	if err := s.purgePrimaryRows(ctx, lease.RequestID, recorded); err != nil {
		return unconfirmed, err
	}
	if recorded {
		return bookdelete.PrimaryPurgeAlreadyRecorded, nil
	}

	if err := s.recordPrimaryPurge(ctx, lease); err != nil {
		return unconfirmed, err
	}

	return bookdelete.PrimaryPurgeRecorded, nil
}

func (s *Store) checkPrimaryPurge(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	var beforeDeadline, valid, recorded bool
	err := s.scope.Scan(ctx, s.pool, checkPrimaryPurge, bookLeaseArguments(lease),
		&beforeDeadline, &valid, &recorded)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, bookdelete.ErrLeaseLost
	}
	if err != nil {
		return false, unavailable(err)
	}

	if !valid {
		return false, bookdelete.ErrIntegrity
	}
	if !beforeDeadline && !recorded {
		return false, bookdelete.ErrExecutionDeadline
	}

	return recorded, nil
}

// The two existing checks bind all live Session, Artifact, Revision, Run,
// attempt, dispatch, and temporary-copy identities to the frozen workset.
func (s *Store) requirePrimaryPurgeEvidence(ctx context.Context, lease bookdelete.Lease, parentID account.ID) error {
	for _, query := range []string{computeRuntimeEvidence, temporaryCopiesEvidence} {
		var valid, ready bool
		var lastProof time.Time
		var checkpoint *time.Time
		err := s.scope.Scan(ctx, s.pool, query,
			[]any{lease.RequestID, int64(parentID), lease.BookID, lease.OwnerID}, &valid, &ready, &lastProof, &checkpoint)
		if err != nil {
			return unavailable(err)
		}
		if !valid || !ready || checkpoint == nil || checkpoint.Before(lastProof) {
			return bookdelete.ErrIntegrity
		}
	}

	return nil
}

func (s *Store) recordPrimaryPurge(ctx context.Context, lease bookdelete.Lease) error {
	var checkedAt time.Time
	err := s.scope.Scan(ctx, s.pool, finishPrimaryPurge, bookLeaseArguments(lease), &checkedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.checkPrimaryPurge(ctx, lease); err != nil {
			return err
		}
		return bookdelete.ErrIntegrity
	}
	if err != nil {
		return unavailable(err)
	}

	inserted, err := s.scope.Exec(ctx, s.pool, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
VALUES ($1,'PRIMARY_DATA',$2)`, lease.RequestID, checkedAt)
	if err != nil {
		return unavailable(err)
	}
	if inserted != 1 {
		return bookdelete.ErrIntegrity
	}

	return nil
}

const checkPrimaryPurge = executionDecisionTime + `
SELECT ` + beforeExecutionDeadline + `,
       isfinite(r.requested_at) AND isfinite(r.updated_at)
        AND evidence.ready AND evidence.valid
        AND (p.request_id IS NULL OR (isfinite(p.verified_at)
             AND p.verified_at BETWEEN evidence.latest AND LEAST(r.updated_at,decision.at))),
       p.request_id IS NOT NULL
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + `
LEFT JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + bookExecutionCarrier

const finishPrimaryPurge = executionDecisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL
FROM decision
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + bookExecutionCarrier + `
RETURNING decision.at`
