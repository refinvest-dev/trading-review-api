package artifactdeletion

const originalExecution = `
    r.id>0 AND r.owner_member_id>0 AND r.target_id>0
    AND r.target_type='TRADING_SOURCE_ARTIFACT' AND r.requested_scope='RAW_ONLY'
    AND r.execution_policy_version='DELETION_EXECUTION_V1' AND r.remediation_of IS NULL
    AND r.state IN ('REQUESTED','CANCELLING_JOBS','PURGING_PRIMARY','PURGING_OBJECTS')
    AND r.completed_at IS NULL AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT'
    AND (r.account_count,r.book_count,r.import_session_count,r.artifact_count,
         r.ledger_revision_count,r.analysis_run_count,r.reprocessing_run_count)=(0,0,0,1,0,0,0)
    AND r.deletion_generation>0 AND r.version>=0
    AND isfinite(r.requested_at) AND isfinite(r.revoked_at) AND isfinite(r.updated_at)
    AND r.updated_at>=GREATEST(r.requested_at,r.revoked_at)
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w WHERE w.request_id=r.id AND w.captured_at=r.requested_at)
    AND EXISTS (SELECT 1 FROM trading_raw_artifact_deletion_details d
        WHERE d.request_id=r.id AND d.normalization_inventory_hash IS NOT NULL)
    AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks o
        WHERE o.request_id=r.id AND o.artifact_id=r.target_id AND o.session_id=s.session_id
          AND o.artifact_role IN ('TRADE_HISTORY','POSITION_HISTORY'))
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t
        WHERE t.owner_member_id=r.owner_member_id AND t.target_type=r.target_type
          AND t.target_id=r.target_id AND t.deletion_request_id=r.id)
    AND (SELECT count(*) FROM trading_deletion_session_tasks p WHERE p.request_id=r.id)=1
    AND (SELECT count(*) FROM trading_deletion_object_tasks p WHERE p.request_id=r.id)=1
    AND s.account_id>0 AND s.book_id>0 AND s.session_id>0`

const executionDeadline = `r.requested_at+interval '24 hours'`

// Claim is a queue-only transaction. The Account control is read for identity,
// but never locked while the queue holds the request row.
const claimRawArtifactDeletion = `
WITH candidate AS (
    SELECT r.id,s.account_id FROM trading_deletion_requests r
    JOIN trading_deletion_session_tasks s ON s.request_id=r.id
    JOIN trading_account_controls a ON a.account_id=s.account_id AND a.owner_member_id=r.owner_member_id
    WHERE ` + originalExecution + `
      AND (r.next_attempt_at<=statement_timestamp() OR ` + executionDeadline + `<=statement_timestamp())
      AND ((r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL)
        OR (r.execution_lease_token IS NOT NULL AND r.execution_lease_expires_at<=statement_timestamp()))
    ORDER BY r.next_attempt_at,r.requested_at,r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE trading_deletion_requests r
SET execution_lease_token=gen_random_uuid(),
    execution_lease_expires_at=clock_timestamp()+$1::bigint*interval '1 millisecond'
FROM candidate c WHERE r.id=c.id
RETURNING r.id,r.owner_member_id,c.account_id,r.target_id,r.deletion_generation,r.version,r.state,
    r.execution_lease_token,r.execution_lease_expires_at`

const leaseBinding = `r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.deletion_generation=$4
    AND r.execution_lease_token=$5`

const lockRawArtifactExecution = `
SELECT r.version,r.state,r.execution_lease_expires_at,` + executionDeadline + `,s.session_id
FROM trading_deletion_requests r JOIN trading_deletion_session_tasks s ON s.request_id=r.id
WHERE ` + leaseBinding + ` AND s.account_id=$6 AND ` + originalExecution + `
    AND isfinite(r.execution_lease_expires_at)
FOR UPDATE OF r`

const decisionTime = `WITH decision AS MATERIALIZED (SELECT clock_timestamp() AS at)`
const liveLease = leaseBinding + ` AND r.version=$6 AND r.state=$7 AND r.execution_lease_expires_at>decision.at`

const beginRawCancellation = decisionTime + `
UPDATE trading_deletion_requests r
SET state='CANCELLING_JOBS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision WHERE ` + liveLease + ` AND ` + executionDeadline + `>decision.at
RETURNING r.version,r.state`

// Used when a bounded step finishes, waits, or expires. Proofs are written in
// the same transaction as the decision time, version change and lease release.
const yieldRawExecution = decisionTime + `,
eligible AS (
    SELECT r.id,decision.at,` + executionDeadline + ` AS deadline,` + executionDeadline + `<=decision.at AS expired
    FROM trading_deletion_requests r CROSS JOIN decision
    WHERE ` + liveLease + ` AND ($9 OR ` + executionDeadline + `>decision.at)
)
UPDATE trading_deletion_requests r
SET state=CASE WHEN e.expired THEN 'FAILED' ELSE r.state END,
    failure_code=CASE WHEN e.expired THEN 'DELETION_PARTIALLY_COMPLETED' ELSE r.failure_code END,
    version=r.version+1,updated_at=GREATEST(r.updated_at,e.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN e.expired THEN 'infinity'
        ELSE LEAST(e.deadline,e.at+$8::bigint*interval '1 millisecond') END
FROM eligible e WHERE r.id=e.id
RETURNING e.at,e.expired,CASE WHEN e.expired THEN NULL ELSE r.next_attempt_at END`
