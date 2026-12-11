package bookdeletion

import (
	"context"
	"math"
	"slices"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// Complete closes the retained original Book request with all six checkpoints.
// A false result means the raw storage checkpoints are still pending.
func (s *Store) Complete(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if lease.Version == math.MaxInt64 {
		return false, bookdelete.ErrIntegrity
	}
	if err := s.lockRawStorage(ctx, lease); err != nil {
		return false, err
	}
	raw, err := s.readRawStorageEvidence(ctx, lease.RequestID)
	if err != nil || !raw.recorded() {
		return false, err
	}

	rows, err := s.primaryPurgeRelations(ctx)
	if err != nil {
		return false, err
	}
	// A retained ACK envelope is control data. Its dispatcher can mark it
	// acknowledged while deletion is still running.
	rows = slices.DeleteFunc(rows, func(row primaryPurgeRows) bool {
		return row.table == "trading_normalization_ack_dispatches"
	})
	if err := s.verifyPrimaryRowsAbsent(ctx, lease.RequestID, rows); err != nil {
		return false, err
	}

	var reprocessingAbsent bool
	err = s.scope.Scan(ctx, s.pool, emptyReprocessingCoverage, []any{lease.RequestID, lease.BookID}, &reprocessingAbsent)
	if err != nil {
		return false, unavailable(err)
	}
	if !reprocessingAbsent {
		return false, bookdelete.ErrIntegrity
	}

	updated, err := s.scope.Exec(ctx, s.pool, completeBookDeletion, bookLeaseArguments(lease)...)
	if err != nil {
		return false, unavailable(err)
	}
	if updated != 1 {
		if _, err := s.rawStorageWindow(ctx, lease); err != nil {
			return false, err
		}
		return false, bookdelete.ErrIntegrity
	}

	return true, nil
}

const emptyReprocessingCoverage = `
SELECT NOT EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_tasks WHERE request_id=$1)
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_run_identities WHERE trading_book_id=$2)`

const completeBookDeletion = executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='COMPLETED',version=r.version+1,completed_at=decision.at,updated_at=decision.at,
    backup_purge_due_at=decision.at + interval '720 hours',failure_code=NULL,
    execution_lease_token=NULL,execution_lease_expires_at=NULL,next_attempt_at='infinity'
FROM decision
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
  AND isfinite(r.revoked_at) AND decision.at>=GREATEST(r.updated_at,r.revoked_at)
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + bookExecutionCarrier
