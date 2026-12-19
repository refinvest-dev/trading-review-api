package accountdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/deletionworkset"

// Every task is still the Record workset of an internal Book. The original
// copy keys distinguish missing Object tasks from a genuinely empty scope. A task
// without a locator can only be verified at admission; every other proof comes
// after the internal Book rows are gone.
const internalRawEvidence = `
WITH tasks AS (
    SELECT * FROM trading_deletion_object_tasks WHERE request_id=$1
), expected_copies AS (
    SELECT 'ARTIFACT' AS kind,artifact_id::text AS id,'' AS role FROM tasks
    UNION
    SELECT 'RAW_SLOT',session_id::text,artifact_role FROM tasks
), captured_copies AS (
    SELECT scope_type,scope_id,artifact_role FROM trading_deletion_copy_tasks
    WHERE request_id=$1 AND scope_type IN ('ARTIFACT','RAW_SLOT')
), primary_floor AS (
    SELECT max(verified_at) AS at FROM trading_account_deletion_book_primary WHERE request_id=$1
), proof AS (
    SELECT count(*) AS count,
           max(verified_at) AS latest FROM tasks
)
SELECT p.at IS NOT NULL
       AND (EXISTS (SELECT 1 FROM trading_account_deletion_books b WHERE b.request_id=$1
                    AND b.live_at_admission AND b.independent_request_id IS NOT NULL)
            OR r.artifact_count=f.count+` + deletionworkset.DelegatedArtifacts + `)
       AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.artifact_id<=0
           OR t.artifact_role NOT IN ('TRADE_HISTORY','POSITION_HISTORY')
           OR NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks s
                JOIN trading_account_deletion_book_primary b ON b.request_id=s.request_id AND b.book_id=s.book_id
                WHERE s.request_id=t.request_id AND s.session_id=t.session_id AND s.account_id=r.target_id)
           OR (t.verified_at IS NOT NULL AND (NOT isfinite(t.verified_at)
               OR (t.object_key IS NULL AND t.verified_at<>r.requested_at)
               OR (t.object_key IS NOT NULL
                   AND t.verified_at NOT BETWEEN p.at AND LEAST(r.updated_at,statement_timestamp())))))
       AND NOT EXISTS (SELECT 1 FROM tasks GROUP BY session_id,artifact_role HAVING count(*)>1)
       AND NOT EXISTS (SELECT * FROM expected_copies EXCEPT SELECT * FROM captured_copies)
       AND NOT EXISTS (SELECT * FROM captured_copies EXCEPT SELECT * FROM expected_copies)
       AND ((o.request_id IS NULL AND k.request_id IS NULL)
            OR (o.request_id IS NOT NULL AND k.request_id IS NOT NULL
                AND isfinite(o.verified_at) AND o.verified_at=k.verified_at
                AND o.verified_at BETWEEN GREATEST(p.at,f.latest) AND LEAST(r.updated_at,statement_timestamp()))),
       NOT EXISTS (SELECT 1 FROM tasks t WHERE t.verified_at IS NULL
           AND NOT (` + deletionworkset.RawRemovedByRawOnly + `))
       AND NOT EXISTS (SELECT 1 FROM tasks t WHERE NOT (` + deletionworkset.RawLocatorUnclaimed + `))
       AND NOT EXISTS (SELECT 1 FROM trading_artifact_read_grants g
           WHERE g.artifact_id IN (SELECT artifact_id FROM tasks) OR g.session_id IN ` + deletionworkset.CapturedSessionIDs + `)
       AND NOT EXISTS (SELECT 1 FROM trading_source_artifacts a WHERE a.import_session_id IN ` + deletionworkset.CapturedSessionIDs + `)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates u
           WHERE u.import_session_id IN ` + deletionworkset.CapturedSessionIDs + `
              OR u.trading_book_id IN (SELECT book_id FROM trading_account_deletion_book_primary WHERE request_id=$1)),
       o.request_id IS NOT NULL
FROM trading_deletion_requests r CROSS JOIN primary_floor p CROSS JOIN proof f
LEFT JOIN trading_deletion_checkpoints o ON o.request_id=r.id AND o.component='RAW_OBJECTS'
LEFT JOIN trading_deletion_checkpoints k ON k.request_id=r.id AND k.component='RAW_KEYS'
WHERE r.id=$1`

const updateInternalRawObject = `
UPDATE trading_deletion_object_tasks SET verified_at=$6
WHERE request_id=$1 AND artifact_id=$2 AND session_id=$3 AND artifact_role=$4 AND object_key=$5 AND verified_at IS NULL`
