package deletionworkset

// RawLocatorUnclaimed uses the candidate alias t and checks references across scopes.
const RawLocatorUnclaimed = `
       NOT EXISTS (SELECT 1 FROM trading_source_artifacts a
           WHERE a.id=t.artifact_id OR lower(a.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_raw_upload_candidates c
           WHERE c.artifact_id=t.artifact_id OR lower(c.object_key)=lower(t.object_key))
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks other
           WHERE lower(other.object_key)=lower(t.object_key)
             AND (other.artifact_id<>t.artifact_id OR other.session_id IS DISTINCT FROM t.session_id
                  OR other.artifact_role IS DISTINCT FROM t.artifact_role))
`

// Match a single retained locator. Another Artifact, live adoption or upload
// candidate prevents deletion, including aliases on case-insensitive mounts.
const NextRawObject = `
WITH item AS (
    SELECT * FROM trading_deletion_object_tasks
    WHERE request_id=$1 AND verified_at IS NULL AND object_key IS NOT NULL
    ORDER BY artifact_id LIMIT 1
)
SELECT t.artifact_id,t.session_id,t.artifact_role,t.object_key,
       ` + RawLocatorUnclaimed + `
FROM item t`
