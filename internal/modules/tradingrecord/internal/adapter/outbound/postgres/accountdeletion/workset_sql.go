package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

const originalBookRequest = `
    r.target_type='TRADING_BOOK' AND r.requested_scope='BOOK_SUBTREE'
    AND r.remediation_of IS NULL`

const retainedBookBinding = `
    p.request_id=r.id AND p.owner_member_id=r.owner_member_id AND p.book_id=r.target_id
    AND p.deletion_generation=r.deletion_generation
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t WHERE t.owner_member_id=r.owner_member_id
        AND t.target_type=r.target_type AND t.target_id=r.target_id AND t.deletion_request_id=r.id)`

const matchingRetainedBook = `
    b.owner_member_id=p.owner_member_id AND b.account_id=p.account_id
    AND b.deletion_generation=p.deletion_generation AND b.status IN ('DELETION_PENDING','DELETION_FAILED')`

// A missing live Book implies zero contribution to the receipt, but the
// original independent cleanup obligation can still be linked by provenance.
const captureBooks = `
WITH live AS MATERIALIZED (
    SELECT id,status,deletion_generation FROM trading_books
    WHERE owner_member_id=$2 AND account_id=$3 ORDER BY id FOR UPDATE
), retained AS (
    SELECT p.book_id,p.deletion_generation,p.request_id
    FROM trading_book_deletion_parents p JOIN trading_deletion_requests r ON ` + retainedBookBinding + `
    LEFT JOIN trading_books b ON b.id=p.book_id
    WHERE p.owner_member_id=$2 AND p.account_id=$3 AND ` + originalBookRequest + `
        AND (b.id IS NULL OR (` + matchingRetainedBook + `))
), captured AS (
    INSERT INTO trading_account_deletion_books
        (request_id,book_id,book_generation,live_at_admission,independent_request_id,requires_recovery)
    SELECT $1,COALESCE(l.id,p.book_id),COALESCE(l.deletion_generation,p.deletion_generation),l.id IS NOT NULL,p.request_id,
        p.request_id IS NULL AND (l.status IN ('DELETION_PENDING','DELETION_FAILED') OR EXISTS (
            SELECT 1 FROM trading_deleted_resources t
            WHERE t.owner_member_id=$2 AND t.target_type='TRADING_BOOK' AND t.target_id=l.id
        ) OR EXISTS (
            SELECT 1 FROM trading_deletion_requests r
            WHERE r.owner_member_id=$2 AND r.target_id=l.id AND ` + originalBookRequest + `
        ))
    FROM live l FULL JOIN retained p ON p.book_id=l.id
    RETURNING live_at_admission
)
SELECT count(*) FILTER (WHERE live_at_admission) FROM captured`

// An unbound original under the same owner could have been in this Account.
// Keep an unresolved witness without giving the Account authority over it.
const captureUnresolvedBooks = `
INSERT INTO trading_account_deletion_unresolved_books (request_id,unbound_request_id)
SELECT $1,r.id FROM trading_deletion_requests r
WHERE r.owner_member_id=$2 AND ` + originalBookRequest + `
    AND (
        NOT EXISTS (SELECT 1 FROM trading_books b WHERE b.id=r.target_id AND b.owner_member_id=r.owner_member_id)
        OR EXISTS (SELECT 1 FROM trading_book_deletion_parents p JOIN trading_books b ON b.id=r.target_id
            WHERE p.request_id=r.id AND p.account_id=$3 AND NOT (` + matchingRetainedBook + `))
    )
    AND NOT EXISTS (SELECT 1 FROM trading_book_deletion_parents p LEFT JOIN trading_books b ON b.id=r.target_id
        WHERE ` + retainedBookBinding + ` AND (b.id IS NULL OR (` + matchingRetainedBook + `)))`

// Delegated and unverified Books keep their own work. The Account workset only
// contains Record cleanup identities for Books it can plan directly.
const captureInternalBookRows = `
WITH sessions AS (
    INSERT INTO trading_deletion_session_tasks (request_id,session_id,book_id,account_id)
    SELECT $1,s.id,s.trading_book_id,$3
    FROM trading_import_sessions s JOIN trading_account_deletion_books b ON b.book_id=s.trading_book_id
    WHERE b.request_id=$1 AND b.live_at_admission AND NOT b.requires_recovery
        AND b.independent_request_id IS NULL AND s.owner_member_id=$2 AND ` + deletionworkset.NotDelegated + `
    RETURNING session_id,book_id
), artifacts AS (
    INSERT INTO trading_deletion_object_tasks (request_id,artifact_id,object_key,session_id,artifact_role,verified_at)
    SELECT $1,a.id,a.object_key,s.session_id,a.artifact_role,` + deletionworkset.RawVerifiedAtAdmission + `
    FROM trading_source_artifacts a JOIN sessions s ON s.session_id=a.import_session_id
    JOIN trading_deletion_requests q ON q.id=$1
    RETURNING artifact_id
)
INSERT INTO trading_deletion_revision_tasks (request_id,revision_id)
SELECT $1,v.id FROM trading_ledger_revisions v
JOIN sessions s ON s.session_id=v.import_session_id AND s.book_id=v.trading_book_id`
