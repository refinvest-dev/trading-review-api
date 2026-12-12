package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

// Inventory queries bind request, owner, Account and Account generation in
// that order. They run before primary removal under the Account control lock.
const temporaryInventory = `
WITH internal_books AS (
    SELECT b.id FROM trading_account_deletion_books w JOIN trading_books b ON b.id=w.book_id
    WHERE ` + internalBookAuthority + `
), sessions AS (
    SELECT s.id,s.trading_book_id,s.owner_member_id FROM trading_import_sessions s
    JOIN internal_books b ON b.id=s.trading_book_id
), artifacts AS (
    SELECT a.id,a.import_session_id,a.artifact_role,a.object_key,s.trading_book_id
    FROM trading_source_artifacts a JOIN sessions s ON s.id=a.import_session_id
), revisions AS (
    SELECT v.id,v.import_session_id,v.trading_book_id
    FROM trading_ledger_revisions v
    WHERE v.trading_book_id IN (SELECT id FROM internal_books) OR v.import_session_id IN (SELECT id FROM sessions)
), runs AS (
    SELECT n.id,n.import_session_id,n.trading_book_id,n.owner_member_id,n.attempt_token,n.deletion_generation
    FROM trading_normalization_runs n
    WHERE n.trading_book_id IN (SELECT id FROM internal_books) OR n.import_session_id IN (SELECT id FROM sessions)
), attempts AS (
    SELECT id,import_session_id,attempt_token,deletion_generation FROM runs
    UNION
    SELECT n.id,n.import_session_id,a.attempt_token,n.deletion_generation
    FROM trading_normalization_attempts a JOIN runs n ON a.run_id=n.id
), artifact_targets AS (
    SELECT 'RAW_SLOT' AS kind,a.import_session_id::text AS scope_id,a.artifact_role AS role,
        a.id AS artifact_id,a.import_session_id,a.artifact_role,a.object_key,a.trading_book_id,
        encode(sha256(convert_to('RAW:' || a.import_session_id || ':' || a.artifact_role,'UTF8')),'hex') AS storage_key
    FROM artifacts a
    UNION ALL
    SELECT 'ARTIFACT',a.id::text,'',a.id,a.import_session_id,a.artifact_role,a.object_key,a.trading_book_id,
        encode(sha256(convert_to('ARTIFACT:' || a.id,'UTF8')),'hex')
    FROM artifacts a
), captured_copy_keys AS (
    SELECT request_id,scope_type,scope_id,artifact_role FROM trading_deletion_copy_tasks WHERE request_id=$1
), captured_inventory(kind,id,parent,detail,locator) AS (
    SELECT 'SESSION',session_id::text,book_id,account_id::text,NULL::text
    FROM trading_deletion_session_tasks WHERE request_id=$1
    UNION ALL SELECT 'ARTIFACT',artifact_id::text,session_id,artifact_role,object_key
    FROM trading_deletion_object_tasks WHERE request_id=$1
    UNION ALL SELECT 'REVISION',revision_id::text,0,'',NULL::text
    FROM trading_deletion_revision_tasks WHERE request_id=$1
), live_inventory AS (
    SELECT 'SESSION',id::text,trading_book_id,$3::bigint::text,NULL::text FROM sessions
    UNION ALL SELECT 'ARTIFACT',id::text,import_session_id,artifact_role,object_key FROM artifacts
    UNION ALL SELECT 'REVISION',id::text,0,'',NULL::text FROM revisions
), expected_copy_keys AS (
` + deletionworkset.CopyScopes + `
), captured_attempts AS (
    SELECT run_id,session_id,attempt_token,deletion_generation FROM trading_deletion_runtime_tasks WHERE request_id=$1
), item_proofs AS (
    SELECT verified_at FROM trading_deletion_copy_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_revision_tasks WHERE request_id=$1
    UNION ALL SELECT verified_at FROM trading_deletion_runtime_tasks WHERE request_id=$1
), inventory_check AS (
    SELECT w.legacy_copies_verified_at,
      (w.captured_at=r.requested_at
       AND NOT EXISTS (SELECT 1 FROM sessions WHERE owner_member_id<>$2 OR id<=0)
       AND NOT EXISTS (SELECT 1 FROM artifacts GROUP BY import_session_id,artifact_role
           HAVING count(*)<>1 OR min(id)<=0 OR artifact_role NOT IN ('TRADE_HISTORY','POSITION_HISTORY'))
       AND NOT EXISTS (SELECT 1 FROM revisions v LEFT JOIN sessions s ON s.id=v.import_session_id
           WHERE s.trading_book_id IS DISTINCT FROM v.trading_book_id OR v.id='00000000-0000-0000-0000-000000000000')
       AND NOT EXISTS (SELECT 1 FROM runs n LEFT JOIN sessions s ON s.id=n.import_session_id
           WHERE s.trading_book_id IS DISTINCT FROM n.trading_book_id OR n.owner_member_id<>$2 OR n.deletion_generation<0
             OR n.id='00000000-0000-0000-0000-000000000000')
       AND NOT EXISTS (SELECT * FROM live_inventory EXCEPT ALL SELECT * FROM captured_inventory)
       AND NOT EXISTS (SELECT * FROM captured_inventory EXCEPT ALL SELECT * FROM live_inventory)
       AND NOT EXISTS (SELECT * FROM attempts EXCEPT SELECT * FROM captured_attempts)
       AND NOT EXISTS (SELECT * FROM captured_attempts EXCEPT SELECT * FROM attempts)
       AND NOT EXISTS (SELECT * FROM expected_copy_keys EXCEPT SELECT * FROM captured_copy_keys)
       AND NOT EXISTS (SELECT * FROM captured_copy_keys EXCEPT SELECT * FROM expected_copy_keys)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=$1
           AND (t.current_deletion_generation IS DISTINCT FROM $4
             OR t.attempt_token='00000000-0000-0000-0000-000000000000'))
       AND NOT EXISTS (SELECT 1 FROM item_proofs
           WHERE verified_at IS NOT NULL AND (NOT isfinite(verified_at) OR verified_at NOT BETWEEN w.captured_at AND r.updated_at))
       AND (w.legacy_copies_verified_at IS NULL OR (isfinite(w.legacy_copies_verified_at)
           AND w.legacy_copies_verified_at BETWEEN w.captured_at AND r.updated_at))
      ) AS valid
    FROM trading_deletion_worksets w JOIN trading_deletion_requests r ON r.id=w.request_id WHERE r.id=$1
)`
