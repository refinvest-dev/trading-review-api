package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"
)

var bookKind = kind{
	statements:  newStatements(bookLeaseBinding, bookExecutionCarrier, retainedBookCheckpoint),
	claim:       claimBookDeletion,
	lockRequest: lockBookRequest,
	lockLive:    lockBookScope,
	primaryRows: func(ctx context.Context, s *Store) (primaryRows, error) {
		return deletionworkset.BookPrimary(ctx, s.pool, s.scope)
	},
	rootPresent: `
SELECT EXISTS (SELECT 1 FROM trading_books b JOIN trading_deletion_requests r ON r.target_id=b.id WHERE r.id=$1)`,
	computeRuntime:  computeRuntimeEvidence,
	temporaryCopies: temporaryCopiesEvidence,
	derivedEvidence: retainedDerivedEvidence,
	rawEvidence:     rawStorageEvidence,
}

const bookParentIdentity = `
    p.request_id=r.id AND p.owner_member_id=r.owner_member_id
    AND p.book_id=r.target_id AND p.deletion_generation=r.deletion_generation`

const bookLeaseBinding = `
    r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.deletion_generation=$4
    AND r.execution_lease_token=$7
    AND EXISTS (SELECT 1 FROM trading_book_deletion_parents p
        JOIN trading_account_controls a ON a.account_id=p.account_id AND a.owner_member_id=p.owner_member_id
        WHERE ` + bookParentIdentity + ` AND p.account_id=$8)`

// The Record-owned Reprocessing marker is written only by Go admission, in
// the same transaction as the Record workset and Analysis cleanup intent.
// It identifies the original carrier even after the Book row has been purged.
const originalBookCarrier = `
    r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE'
    AND r.execution_policy_version='DELETION_EXECUTION_V1'
    AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT' AND NOT r.legacy_coverage_unknown
    AND r.remediation_of IS NULL AND r.deletion_generation>0 AND r.account_count=0 AND r.book_count=1
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w WHERE w.request_id=r.id)
    AND EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_worksets w
        WHERE w.request_id=r.id AND w.owner_member_id=r.owner_member_id AND w.trading_book_id=r.target_id
          AND w.deletion_generation=r.deletion_generation AND w.run_count=r.reprocessing_run_count)
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t
        WHERE t.owner_member_id=r.owner_member_id AND t.target_type=r.target_type AND t.target_id=r.target_id
          AND t.deletion_request_id=r.id)`

const bookExecutionCarrier = originalBookCarrier + `
    AND r.state IN ('REQUESTED','CANCELLING_JOBS','PURGING_PRIMARY','PURGING_OBJECTS')`

const claimBookDeletion = `
WITH candidate AS (
    SELECT r.id,p.account_id FROM trading_deletion_requests r
    JOIN trading_book_deletion_parents p ON ` + bookParentIdentity + `
    JOIN trading_account_controls a ON a.account_id=p.account_id AND a.owner_member_id=p.owner_member_id
    WHERE ` + bookExecutionCarrier + `
      AND (r.next_attempt_at<=statement_timestamp() OR ` + executionDeadline + `<=statement_timestamp())
      AND ((r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL)
        OR (r.execution_lease_token IS NOT NULL AND r.execution_lease_expires_at<=statement_timestamp()))
    ORDER BY r.next_attempt_at,r.requested_at,r.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE trading_deletion_requests r
SET execution_lease_token=gen_random_uuid(),
    execution_lease_expires_at=clock_timestamp() + $1::bigint * interval '1 millisecond'
FROM candidate
WHERE r.id=candidate.id
RETURNING r.id,r.owner_member_id,candidate.account_id,r.target_id,r.deletion_generation,r.version,r.state,
          r.execution_lease_token,r.execution_lease_expires_at`

const lockBookRequest = `
SELECT r.id FROM trading_deletion_requests r
JOIN trading_book_deletion_parents p ON ` + bookParentIdentity + `
WHERE r.id=$1 AND r.owner_member_id=$2 AND r.target_type='TRADING_BOOK' AND r.target_id=$3
  AND r.deletion_generation=$4 AND p.account_id=$5
FOR UPDATE OF r,p`

const emptyReprocessingCoverage = `
SELECT NOT EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_tasks WHERE request_id=$1)
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_run_identities WHERE trading_book_id=$2)`
