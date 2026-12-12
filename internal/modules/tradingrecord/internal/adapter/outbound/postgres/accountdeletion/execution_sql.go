package accountdeletion

const decisionTime = `WITH decision AS MATERIALIZED (SELECT clock_timestamp() AS at)`
const accountDeadline = `r.requested_at + interval '24 hours'`

const leaseBinding = `
    r.id=$1 AND r.owner_member_id=$2 AND r.target_id=$3 AND r.deletion_generation=$4
    AND r.execution_lease_token=$5`

const leaseIdentity = leaseBinding + ` AND r.version=$6 AND r.state=$7`

// The reprocessing inventory is the Record-owned marker of Go Account
// admission. Legacy Account receipts and remediation have their own rules.
const accountExecutionCarrier = `
    r.id>0 AND r.target_type='TRADING_ACCOUNT' AND r.requested_scope='ACCOUNT_SUBTREE'
    AND r.state IN ('REQUESTED','CANCELLING_JOBS') AND r.completed_at IS NULL
    AND r.execution_policy_version='DELETION_EXECUTION_V1'
    AND r.count_snapshot_status='REQUEST_TIME_SNAPSHOT' AND NOT r.legacy_coverage_unknown
    AND r.remediation_of IS NULL AND r.deletion_generation>0 AND r.account_count=1
    AND isfinite(r.requested_at) AND isfinite(r.revoked_at) AND isfinite(r.updated_at)
    AND r.updated_at>=GREATEST(r.requested_at,r.revoked_at)
    AND EXISTS (SELECT 1 FROM trading_deletion_worksets w
        WHERE w.request_id=r.id AND w.captured_at=r.requested_at)
    AND EXISTS (SELECT 1 FROM trading_reprocessing_account_deletion_worksets w
        WHERE w.request_id=r.id AND w.owner_member_id=r.owner_member_id AND w.account_id=r.target_id
          AND w.deletion_generation=r.deletion_generation AND w.run_count=r.reprocessing_run_count)
    AND EXISTS (SELECT 1 FROM trading_deleted_resources t
        WHERE t.owner_member_id=r.owner_member_id AND t.target_type=r.target_type AND t.target_id=r.target_id
          AND t.deletion_request_id=r.id)`

const claimAccountDeletion = `
WITH candidate AS (
    SELECT r.id FROM trading_deletion_requests r
    JOIN trading_account_controls a ON a.account_id=r.target_id AND a.owner_member_id=r.owner_member_id
    WHERE ` + accountExecutionCarrier + `
      AND (r.next_attempt_at<=statement_timestamp() OR ` + accountDeadline + `<=statement_timestamp())
      AND ((r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL)
        OR (r.execution_lease_token IS NOT NULL AND r.execution_lease_expires_at<=statement_timestamp()))
    ORDER BY r.next_attempt_at,r.requested_at,r.id
    LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE trading_deletion_requests r
SET execution_lease_token=gen_random_uuid(),
    execution_lease_expires_at=clock_timestamp()+$1::bigint*interval '1 millisecond'
FROM candidate WHERE r.id=candidate.id
RETURNING r.id,r.owner_member_id,r.target_id,r.deletion_generation,r.version,r.state,
    r.execution_lease_token,r.execution_lease_expires_at`

const lockAccountExecution = `
SELECT r.version,r.state,r.execution_lease_expires_at FROM trading_deletion_requests r
WHERE ` + leaseBinding + ` AND ` + accountExecutionCarrier + `
    AND isfinite(r.execution_lease_expires_at)
FOR UPDATE OF r`
