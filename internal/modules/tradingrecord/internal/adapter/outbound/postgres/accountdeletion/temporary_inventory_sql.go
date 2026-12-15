package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

const temporaryInventory = accountCancellationInventory + `, artifacts AS (
    SELECT a.id,a.import_session_id,a.artifact_role,a.object_key,s.trading_book_id
    FROM trading_source_artifacts a JOIN sessions s ON s.id=a.import_session_id
), revisions AS (
    SELECT v.id,v.import_session_id,v.trading_book_id
    FROM trading_ledger_revisions v
    WHERE v.trading_book_id IN (SELECT id FROM internal_books) OR v.import_session_id IN (SELECT id FROM sessions)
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
    UNION ALL SELECT 'ARTIFACT',t.artifact_id::text,t.session_id,t.artifact_role,
           CASE WHEN t.object_key IS NOT NULL AND EXISTS (
                    SELECT 1 FROM trading_source_artifacts a
                    WHERE a.id=t.artifact_id AND a.retention_status='DELETED' AND a.object_key IS NULL)
                AND EXISTS (
                    SELECT 1 FROM trading_deletion_object_tasks o
                    JOIN trading_deletion_requests q ON q.id=o.request_id AND q.requested_scope='RAW_ONLY'
                        AND q.target_type='TRADING_SOURCE_ARTIFACT'
                    JOIN trading_deletion_checkpoints k ON k.request_id=q.id AND k.component='RAW_KEYS'
                    WHERE o.artifact_id=t.artifact_id AND o.request_id<>t.request_id AND o.object_key=t.object_key)
                THEN NULL ELSE t.object_key END
    FROM trading_deletion_object_tasks t WHERE t.request_id=$1
    UNION ALL SELECT 'REVISION',revision_id::text,0,'',NULL::text
    FROM trading_deletion_revision_tasks WHERE request_id=$1
), live_inventory AS (
    SELECT 'SESSION',id::text,trading_book_id,$3::bigint::text,NULL::text FROM sessions
    UNION ALL SELECT 'ARTIFACT',id::text,import_session_id,artifact_role,object_key FROM artifacts
    UNION ALL SELECT 'REVISION',id::text,0,'',NULL::text FROM revisions
), expected_copy_keys AS (
` + deletionworkset.CopyScopes + `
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
       AND NOT EXISTS (SELECT * FROM live_inventory EXCEPT ALL SELECT * FROM captured_inventory)
       AND NOT EXISTS (SELECT * FROM captured_inventory EXCEPT ALL SELECT * FROM live_inventory)
       AND NOT EXISTS (SELECT * FROM expected_copy_keys EXCEPT SELECT * FROM captured_copy_keys)
       AND NOT EXISTS (SELECT * FROM captured_copy_keys EXCEPT SELECT * FROM expected_copy_keys)
       ` + normalizationAttemptsMatch + `
       AND NOT EXISTS (SELECT 1 FROM item_proofs
           WHERE verified_at IS NOT NULL AND (NOT isfinite(verified_at) OR verified_at NOT BETWEEN w.captured_at AND r.updated_at))
       AND (w.legacy_copies_verified_at IS NULL OR (isfinite(w.legacy_copies_verified_at)
           AND w.legacy_copies_verified_at BETWEEN w.captured_at AND r.updated_at))
      ) AS valid
    FROM trading_deletion_worksets w JOIN trading_deletion_requests r ON r.id=w.request_id WHERE r.id=$1
)`
