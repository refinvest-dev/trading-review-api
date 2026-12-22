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

// RawRemovedByRawOnly uses the task alias t and the parent request alias r. A
// task captured without a locator is proven only by a completed Raw-only request
// that recorded the absence of that Artifact's original and keys. Any other
// missing locator stays unknown.
const RawRemovedByRawOnly = `
       t.object_key IS NULL AND EXISTS (SELECT 1 FROM trading_deletion_requests d
           WHERE d.owner_member_id=r.owner_member_id AND d.requested_scope='RAW_ONLY'
             AND d.target_type='TRADING_SOURCE_ARTIFACT' AND d.target_id=t.artifact_id
             AND d.state='COMPLETED'
             AND (SELECT count(*) FROM trading_deletion_checkpoints c
                  WHERE c.request_id=d.id AND c.component IN ('RAW_OBJECTS','RAW_KEYS'))=2)
`

// originalCleared uses the Artifact alias a. Retention cleanup and the Raw-only
// terminal transition both leave this row.
const originalCleared = `a.retention_status='DELETED' AND a.object_key IS NULL
                 AND a.wrapped_dek IS NULL AND a.key_version IS NULL
                 AND isfinite(a.deleted_at)`

// LocatorClearedAfterAdmission explains why a captured locator no longer matches
// the Artifact alias a. It is not proof of absence: the Object task keeps its
// locator and stays unverified until the raw phase checks that file. deleted_at is
// not compared with requested_at because Core observes it before its own commit.
const LocatorClearedAfterAdmission = `(` + originalCleared + ` AND a.deleted_at<=statement_timestamp())`

// RawVerifiedAtAdmission is the verified_at of a new Object task. It uses the
// Artifact alias a and the admitted request alias q. Retention cleanup clears the
// locator and keys only after it found no object in its own storage root, so the
// DELETED row alone is not the whole proof: TEMPORARY_COPIES inspects the slot in
// every root before the raw phase can start. An Artifact with any Raw-only
// request stays unverified here and is judged by RawRemovedByRawOnly.
const RawVerifiedAtAdmission = `
       CASE WHEN ` + originalCleared + ` AND a.deleted_at<=q.requested_at
                 AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests d
                     WHERE d.target_type='TRADING_SOURCE_ARTIFACT' AND d.target_id=a.id)
            THEN q.requested_at END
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
