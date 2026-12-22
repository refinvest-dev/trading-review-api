package bookdeletion

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset"

var rawStorageEvidence = rawEvidenceQuery(`c.trading_book_id=r.target_id OR c.import_session_id IN ` + purgeSessionIDs)

// rawEvidenceQuery takes the predicate that finds the scope's upload candidates.
func rawEvidenceQuery(candidateScope string) string {
	return `
WITH tasks AS (SELECT * FROM trading_deletion_object_tasks WHERE request_id=$1),
summary AS (
    SELECT count(*) AS count,
           max(verified_at) FILTER (WHERE isfinite(verified_at)) AS latest
    FROM tasks
)
SELECT r.artifact_count=summary.count+` + deletionworkset.DelegatedArtifacts + ` AND NOT EXISTS (SELECT 1 FROM tasks t
           WHERE t.verified_at IS NOT NULL AND (NOT isfinite(t.verified_at)
               OR t.verified_at NOT BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp())))
       AND (o.request_id IS NULL OR (isfinite(o.verified_at) AND o.verified_at<=LEAST(r.updated_at,statement_timestamp())))
       AND (k.request_id IS NULL OR (isfinite(k.verified_at) AND k.verified_at<=LEAST(r.updated_at,statement_timestamp()))),
       NOT EXISTS (SELECT 1 FROM tasks t WHERE t.verified_at IS NULL
           AND NOT (` + deletionworkset.RawRemovedByRawOnly + `)),
       NOT EXISTS (SELECT 1 FROM trading_source_artifacts a
           WHERE a.id IN (SELECT artifact_id FROM tasks) OR a.import_session_id IN ` + purgeSessionIDs + `
              OR EXISTS (SELECT 1 FROM tasks t WHERE lower(t.object_key)=lower(a.object_key)))
       AND NOT EXISTS (SELECT 1 FROM trading_artifact_read_grants g
           WHERE g.artifact_id IN (SELECT artifact_id FROM tasks) OR g.session_id IN ` + purgeSessionIDs + `)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c
           WHERE ` + candidateScope + `
              OR EXISTS (SELECT 1 FROM tasks t WHERE lower(t.object_key)=lower(c.object_key))),
       GREATEST(d.verified_at,summary.latest),
       CASE WHEN isfinite(o.verified_at) THEN o.verified_at END,
       CASE WHEN isfinite(k.verified_at) THEN k.verified_at END
FROM trading_deletion_requests r CROSS JOIN summary
JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
LEFT JOIN trading_deletion_checkpoints o ON o.request_id=r.id AND o.component='RAW_OBJECTS'
LEFT JOIN trading_deletion_checkpoints k ON k.request_id=r.id AND k.component='RAW_KEYS'
WHERE r.id=$1`
}
