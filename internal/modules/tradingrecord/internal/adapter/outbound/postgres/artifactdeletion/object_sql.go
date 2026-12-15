package artifactdeletion

const advanceRawPhase = decisionTime + `
UPDATE trading_deletion_requests r
SET state=$8,version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision WHERE ` + liveLease + ` AND ` + executionDeadline + `>decision.at
RETURNING r.version,r.state`

// Waits when another claim on the locator exists; a different Artifact row,
// candidate or task sharing it (including case aliases) is not resolved here.
const nextRawObject = `
WITH item AS (
    SELECT * FROM trading_deletion_object_tasks
    WHERE request_id=$1 AND verified_at IS NULL AND object_key IS NOT NULL
    ORDER BY artifact_id LIMIT 1
)
SELECT t.artifact_id,t.session_id,t.artifact_role,t.object_key,
       EXISTS (SELECT 1 FROM trading_source_artifacts a WHERE a.id=t.artifact_id
               AND a.import_session_id=t.session_id AND a.artifact_role=t.artifact_role
               AND a.object_key=t.object_key AND a.retention_status='DELETION_PENDING')
       AND NOT EXISTS (SELECT 1 FROM trading_source_artifacts a
           WHERE a.id<>t.artifact_id AND lower(a.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c
           WHERE c.artifact_id=t.artifact_id OR lower(c.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks other
           WHERE lower(other.object_key)=lower(t.object_key)
             AND (other.request_id<>t.request_id OR other.artifact_id<>t.artifact_id))
FROM item t`
