package bookdeletion

const rawStorageWindow = executionDecisionTime + `
SELECT LEAST(r.execution_lease_expires_at,` + executionDeadline + `),
       (` + validRetainedPrimaryCheckpoint + `)
           AND d.request_id IS NOT NULL AND isfinite(d.verified_at)
           AND d.verified_at BETWEEN p.verified_at AND LEAST(r.updated_at,decision.at),
       ` + beforeExecutionDeadline + `
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
LEFT JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
    AND r.execution_lease_expires_at>decision.at AND ` + bookExecutionCarrier

// Match a single retained locator. Another Artifact, live adoption or upload
// candidate prevents deletion, including aliases on case-insensitive mounts.
const nextRawObject = `
WITH item AS (
    SELECT * FROM trading_deletion_object_tasks
    WHERE request_id=$1 AND verified_at IS NULL AND object_key IS NOT NULL
    ORDER BY artifact_id LIMIT 1
)
SELECT t.artifact_id,t.session_id,t.artifact_role,t.object_key,
       NOT EXISTS (SELECT 1 FROM trading_source_artifacts a
           WHERE a.id=t.artifact_id OR lower(a.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c
           WHERE c.artifact_id=t.artifact_id OR lower(c.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks other
           WHERE lower(other.object_key)=lower(t.object_key)
             AND (other.artifact_id<>t.artifact_id OR other.session_id IS DISTINCT FROM t.session_id
                  OR other.artifact_role IS DISTINCT FROM t.artifact_role))
FROM item t`

const rawStorageEvidence = `
WITH tasks AS (SELECT * FROM trading_deletion_object_tasks WHERE request_id=$1),
summary AS (
    SELECT count(*) AS count,count(*) FILTER (WHERE verified_at IS NULL)=0 AS all_verified,
           max(verified_at) FILTER (WHERE isfinite(verified_at)) AS latest
    FROM tasks
)
SELECT r.artifact_count=summary.count AND NOT EXISTS (SELECT 1 FROM tasks t
           WHERE t.verified_at IS NOT NULL AND (NOT isfinite(t.verified_at)
               OR t.verified_at NOT BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp())))
       AND (o.request_id IS NULL OR (isfinite(o.verified_at) AND o.verified_at<=LEAST(r.updated_at,statement_timestamp())))
       AND (k.request_id IS NULL OR (isfinite(k.verified_at) AND k.verified_at<=LEAST(r.updated_at,statement_timestamp()))),
       summary.all_verified,
       NOT EXISTS (SELECT 1 FROM trading_source_artifacts a
           WHERE a.id IN (SELECT artifact_id FROM tasks) OR a.import_session_id IN ` + purgeSessionIDs + `
              OR EXISTS (SELECT 1 FROM tasks t WHERE lower(t.object_key)=lower(a.object_key)))
       AND NOT EXISTS (SELECT 1 FROM trading_artifact_read_grants g
           WHERE g.artifact_id IN (SELECT artifact_id FROM tasks) OR g.session_id IN ` + purgeSessionIDs + `)
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c
           WHERE c.trading_book_id=r.target_id OR c.import_session_id IN ` + purgeSessionIDs + `
              OR EXISTS (SELECT 1 FROM tasks t WHERE lower(t.object_key)=lower(c.object_key))),
       GREATEST(d.verified_at,summary.latest),
       CASE WHEN isfinite(o.verified_at) THEN o.verified_at END,
       CASE WHEN isfinite(k.verified_at) THEN k.verified_at END
FROM trading_deletion_requests r CROSS JOIN summary
JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
LEFT JOIN trading_deletion_checkpoints o ON o.request_id=r.id AND o.component='RAW_OBJECTS'
LEFT JOIN trading_deletion_checkpoints k ON k.request_id=r.id AND k.component='RAW_KEYS'
WHERE r.id=$1`

const finishRawStorageLease = executionDecisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN $9::bigint>0 THEN LEAST(` + executionDeadline + `,decision.at + $9 * interval '1 second')
        ELSE r.next_attempt_at END
FROM decision
WHERE ` + bookLeaseIdentity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
    AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
    AND ` + bookExecutionCarrier + `
RETURNING decision.at`
