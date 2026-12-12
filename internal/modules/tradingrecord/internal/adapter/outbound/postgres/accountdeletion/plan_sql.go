package accountdeletion

// Validate the fixed live membership count once, when entering execution.
// A live Book created outside the captured range must remain blocked.
const originalBookCoverage = `
SELECT (SELECT count(*) FROM trading_account_deletion_books x WHERE x.request_id=$1 AND x.live_at_admission)=r.book_count
    AND NOT EXISTS (
        SELECT 1 FROM trading_books b WHERE b.owner_member_id=$2 AND b.account_id=$3
        AND NOT EXISTS (
            SELECT 1 FROM trading_account_deletion_books x WHERE x.request_id=$1 AND x.book_id=b.id AND x.live_at_admission))
FROM trading_deletion_requests r WHERE r.id=$1`

const startAccountCancellation = decisionTime + `
UPDATE trading_deletion_requests r
SET state='CANCELLING_JOBS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision WHERE ` + leaseIdentity + ` AND r.state='REQUESTED'
    AND r.execution_lease_expires_at>decision.at AND ` + accountDeadline + `>decision.at
RETURNING r.version,r.state`

// Only captured Book identities enter the plan. COMPLETED carries a proof
// obligation and is never converted into an Account absence checkpoint here.
const accountBookPlan = `
WITH page AS MATERIALIZED (
    SELECT book_id,book_generation,independent_request_id,requires_recovery
    FROM trading_account_deletion_books
    WHERE request_id=$1 AND book_id>$4 ORDER BY book_id LIMIT $5
), classified AS (
SELECT w.book_id,w.book_generation,w.independent_request_id,r.version,r.completed_at,
    CASE
        WHEN w.requires_recovery THEN 'RECOVERY_REQUIRED'
        WHEN w.independent_request_id IS NULL THEN
            CASE WHEN b.owner_member_id=$2 AND b.account_id=$3 AND b.deletion_generation=w.book_generation
                       AND b.status IN ('ACTIVE','ARCHIVED') AND t.target_id IS NULL
                       AND NOT EXISTS(SELECT 1 FROM trading_deletion_requests d
                           WHERE d.owner_member_id=$2 AND d.target_type='TRADING_BOOK'
                               AND d.target_id=w.book_id AND d.remediation_of IS NULL)
                 THEN 'INTERNAL' ELSE 'RECOVERY_REQUIRED' END
        WHEN r.id IS NULL OR p.request_id IS NULL OR t.deletion_request_id IS DISTINCT FROM r.id THEN 'RECOVERY_REQUIRED'
        WHEN b.id IS NOT NULL AND
             (b.owner_member_id<>$2 OR b.account_id<>$3 OR b.deletion_generation<>w.book_generation
                OR b.status NOT IN ('DELETION_PENDING','DELETION_FAILED')) THEN 'RECOVERY_REQUIRED'
        WHEN r.state='COMPLETED' AND isfinite(r.completed_at) AND b.id IS NULL THEN 'PROOF_REQUIRED'
        WHEN r.state IN ('PURGING_PRIMARY','PURGING_OBJECTS')
          OR (r.state IN ('REQUESTED','CANCELLING_JOBS') AND b.id IS NOT NULL) THEN 'WAITING'
        ELSE 'RECOVERY_REQUIRED'
    END AS disposition
FROM page w
LEFT JOIN trading_books b ON b.id=w.book_id
LEFT JOIN trading_deletion_requests r ON r.id=w.independent_request_id AND r.owner_member_id=$2 AND r.target_id=w.book_id
    AND r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE'
    AND r.remediation_of IS NULL AND r.deletion_generation=w.book_generation
LEFT JOIN trading_book_deletion_parents p ON p.request_id=r.id AND p.owner_member_id=$2 AND p.account_id=$3
    AND p.book_id=w.book_id AND p.deletion_generation=w.book_generation
LEFT JOIN trading_deleted_resources t ON t.target_type='TRADING_BOOK' AND t.owner_member_id=$2 AND t.target_id=w.book_id
)
SELECT w.book_id,w.book_generation,w.independent_request_id,w.disposition,
    w.disposition='PROOF_REQUIRED' AND EXISTS (
        SELECT 1 FROM trading_account_deletion_book_proofs p
        WHERE p.request_id=$1 AND p.book_id=w.book_id AND p.account_generation=$6
            AND p.book_request_id=w.independent_request_id AND p.book_generation=w.book_generation
            AND p.book_version=w.version AND p.book_completed_at=w.completed_at
            AND p.verified_at<=statement_timestamp()
    )
FROM classified w ORDER BY w.book_id`
