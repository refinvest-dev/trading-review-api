package accountdeletion

// The shared Account control and the Account row are already locked.
const lockInternalPrimaryBooks = `
SELECT b.id FROM trading_books b JOIN trading_account_deletion_books w ON w.book_id=b.id
WHERE ` + internalBookAuthority + `
ORDER BY b.id FOR UPDATE OF b`

const internalPrimaryInventory = `
SELECT count(w.book_id),count(p.book_id),
    COALESCE(bool_and(w.live_at_admission AND NOT w.requires_recovery AND
        (p.book_id IS NULL OR (p.account_generation=r.deletion_generation
            AND p.book_generation=w.book_generation AND isfinite(p.verified_at)
            AND p.verified_at BETWEEN GREATEST(runtime.verified_at,copies.verified_at)
                AND LEAST(r.updated_at,statement_timestamp())))),true)
    AND count(DISTINCT p.verified_at)<=1
    AND NOT EXISTS (
        SELECT 1 FROM trading_account_deletion_book_primary b JOIN trading_account_deletion_books d
            ON d.request_id=b.request_id AND d.book_id=b.book_id
        WHERE b.request_id=$1 AND d.independent_request_id IS NOT NULL)
FROM trading_account_deletion_books w
JOIN trading_deletion_requests r ON r.id=w.request_id
JOIN trading_deletion_checkpoints runtime ON runtime.request_id=r.id AND runtime.component='COMPUTE_RUNTIME'
JOIN trading_deletion_checkpoints copies ON copies.request_id=r.id AND copies.component='TEMPORARY_COPIES'
LEFT JOIN trading_account_deletion_book_primary p ON p.request_id=w.request_id AND p.book_id=w.book_id
WHERE w.request_id=$1 AND w.independent_request_id IS NULL`

const bindInternalRevisionBooks = `
WITH bound AS (
    INSERT INTO trading_account_deletion_revision_books (request_id,revision_id,book_id,session_id)
    SELECT t.request_id,v.id,v.trading_book_id,v.import_session_id
    FROM trading_deletion_revision_tasks t JOIN trading_ledger_revisions v ON v.id=t.revision_id
    JOIN trading_deletion_session_tasks s ON s.request_id=t.request_id AND s.session_id=v.import_session_id
        AND s.book_id=v.trading_book_id
    JOIN trading_account_deletion_books w ON w.request_id=t.request_id AND w.book_id=s.book_id
        AND w.live_at_admission AND NOT w.requires_recovery AND w.independent_request_id IS NULL
    WHERE t.request_id=$1
    RETURNING revision_id
)
SELECT count(*)=(SELECT count(*) FROM trading_deletion_revision_tasks WHERE request_id=$1) FROM bound`

const insertInternalBookTombstones = `
INSERT INTO trading_deleted_resources (owner_member_id,target_type,target_id,deletion_request_id)
SELECT r.owner_member_id,'TRADING_BOOK',w.book_id,r.id
FROM trading_account_deletion_books w JOIN trading_deletion_requests r ON r.id=w.request_id
WHERE w.request_id=$1 AND w.live_at_admission AND NOT w.requires_recovery AND w.independent_request_id IS NULL`

const recordInternalBookPrimary = `
INSERT INTO trading_account_deletion_book_primary (request_id,book_id,account_generation,book_generation,verified_at)
SELECT w.request_id,w.book_id,r.deletion_generation,w.book_generation,$2
FROM trading_account_deletion_books w JOIN trading_deletion_requests r ON r.id=w.request_id
WHERE w.request_id=$1 AND w.live_at_admission AND NOT w.requires_recovery AND w.independent_request_id IS NULL`

const retainedInternalBookControl = `
SELECT NOT EXISTS (
    SELECT 1 FROM trading_account_deletion_books w JOIN trading_deletion_requests r ON r.id=w.request_id
    WHERE w.request_id=$1 AND w.independent_request_id IS NULL AND
        (NOT EXISTS (SELECT 1 FROM trading_deleted_resources t
            WHERE t.owner_member_id=r.owner_member_id AND t.target_type='TRADING_BOOK'
                AND t.target_id=w.book_id AND t.deletion_request_id=r.id)
         OR EXISTS (SELECT 1 FROM trading_deletion_requests r
            WHERE r.owner_member_id=$2 AND r.target_id=w.book_id AND ` + originalBookRequest + `)))
AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks t WHERE t.request_id=$1
    AND (t.account_id<>$3 OR NOT EXISTS (SELECT 1 FROM trading_account_deletion_book_primary p
        WHERE p.request_id=t.request_id AND p.book_id=t.book_id)))
AND NOT EXISTS (SELECT 1 FROM trading_deletion_revision_tasks v WHERE v.request_id=$1
    AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_revision_books b
        JOIN trading_account_deletion_book_primary p ON p.request_id=b.request_id AND p.book_id=b.book_id
        JOIN trading_deletion_session_tasks s ON s.request_id=b.request_id AND s.session_id=b.session_id
            AND s.book_id=b.book_id
        WHERE b.request_id=v.request_id AND b.revision_id=v.revision_id))`

const internalReprocessingAbsent = `
SELECT NOT EXISTS (SELECT 1 FROM trading_reprocessing_account_deletion_tasks WHERE request_id=$1)
AND NOT EXISTS (
    SELECT 1 FROM trading_reprocessing_run_identities n JOIN trading_account_deletion_books w
        ON w.book_id=n.trading_book_id
    WHERE w.request_id=$1 AND w.independent_request_id IS NULL)`
