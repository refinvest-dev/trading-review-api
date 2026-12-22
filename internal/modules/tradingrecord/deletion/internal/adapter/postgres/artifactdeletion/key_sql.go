package artifactdeletion

// Checkpoint times outside the request window are not evidence. The source is
// clear only when the retained row is DELETED with no locator or key and no
// grant remains; it is pending while the row still waits with its own locator.
const rawObjectEvidence = `
WITH tasks AS (SELECT * FROM trading_deletion_object_tasks WHERE request_id=$1)
SELECT COALESCE((SELECT bool_and(t.verified_at IS NOT NULL AND isfinite(t.verified_at)
                    AND t.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp())) FROM tasks t),false),
       (SELECT count(*) FROM tasks),r.artifact_count,
       (SELECT max(t.verified_at) FROM tasks t WHERE isfinite(t.verified_at)),
       CASE WHEN isfinite(o.verified_at) AND o.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp())
            THEN o.verified_at END,
       CASE WHEN isfinite(k.verified_at) AND k.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,statement_timestamp())
            THEN k.verified_at END,
       EXISTS (SELECT 1 FROM trading_source_artifacts a WHERE a.id=$2 AND a.retention_status='DELETED'
               AND a.object_key IS NULL AND a.wrapped_dek IS NULL AND a.key_version IS NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_artifact_read_grants g WHERE g.artifact_id=$2),
       EXISTS (SELECT 1 FROM trading_source_artifacts a WHERE a.id=$2 AND a.retention_status='DELETION_PENDING'),
       EXISTS (SELECT 1 FROM trading_raw_upload_candidates c WHERE c.artifact_id=$2)
       OR EXISTS (SELECT 1 FROM trading_source_artifacts a JOIN tasks t ON lower(a.object_key)=lower(t.object_key)
                  WHERE a.id<>t.artifact_id)
FROM trading_deletion_requests r
LEFT JOIN trading_deletion_checkpoints o ON o.request_id=r.id AND o.component='RAW_OBJECTS'
LEFT JOIN trading_deletion_checkpoints k ON k.request_id=r.id AND k.component='RAW_KEYS'
WHERE r.id=$1`

const completeRawArtifactDeletion = decisionTime + `
UPDATE trading_deletion_requests r
SET state='COMPLETED',version=r.version+1,completed_at=decision.at,updated_at=decision.at,
    backup_purge_due_at=decision.at+interval '720 hours',failure_code=NULL,
    execution_lease_token=NULL,execution_lease_expires_at=NULL,next_attempt_at='infinity'
FROM decision WHERE ` + liveLease + ` AND ` + executionDeadline + `>decision.at
    AND isfinite(r.revoked_at) AND decision.at>=GREATEST(r.updated_at,r.revoked_at)
RETURNING decision.at`
