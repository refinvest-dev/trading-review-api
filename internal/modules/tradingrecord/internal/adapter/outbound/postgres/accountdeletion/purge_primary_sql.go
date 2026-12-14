package accountdeletion

const accountPrimaryCheckpoint = decisionTime + `
SELECT p.request_id IS NOT NULL,
       available.ready AND available.valid
          AND (p.request_id IS NULL OR (isfinite(p.verified_at)
               AND p.verified_at BETWEEN available.latest AND LEAST(r.updated_at,decision.at)
               AND (NOT EXISTS (SELECT 1 FROM trading_account_deletion_books b
                         WHERE b.request_id=r.id AND b.independent_request_id IS NULL)
                    OR (SELECT count(*)=3 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
                         AND c.component IN ('DERIVED_RESULTS','RAW_OBJECTS','RAW_KEYS')
                         AND c.verified_at BETWEEN available.latest AND p.verified_at)))),
       ` + accountDeadline + `>decision.at
FROM trading_deletion_requests r CROSS JOIN decision
CROSS JOIN LATERAL (
    SELECT count(*)=2 AS ready,max(c.verified_at) AS latest,
           COALESCE(bool_and(isfinite(c.verified_at)
               AND c.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,decision.at)),false) AS valid
    FROM trading_deletion_checkpoints c
    WHERE c.request_id=r.id AND c.component IN ('COMPUTE_RUNTIME','TEMPORARY_COPIES')
) available
LEFT JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'
WHERE ` + leaseIdentity + ` AND r.state IN ('PURGING_PRIMARY','PURGING_OBJECTS')
  AND r.execution_lease_expires_at>decision.at`

const deleteAccountPrimary = `
DELETE FROM trading_accounts WHERE id=$1 AND owner_member_id=$2 AND deletion_generation=$3 AND status='DELETION_PENDING'`

const recordAccountPrimary = `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
SELECT $1,'PRIMARY_DATA',$2
WHERE NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints
    WHERE request_id=$1 AND component IN ('COMPUTE_RUNTIME','TEMPORARY_COPIES','DERIVED_RESULTS','RAW_OBJECTS','RAW_KEYS')
      AND verified_at>$2)`

const yieldAccountPrimaryLease = decisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    next_attempt_at=LEAST(` + accountDeadline + `,decision.at+$8::bigint*interval '1 millisecond'),
    execution_lease_token=NULL,execution_lease_expires_at=NULL
FROM decision
WHERE ` + leaseIdentity + ` AND r.state='PURGING_PRIMARY' AND r.execution_lease_expires_at>decision.at
  AND ` + accountDeadline + `>decision.at AND ` + accountExecutionCarrier + `
  AND EXISTS (SELECT 1 FROM trading_account_controls a
      WHERE a.account_id=r.target_id AND a.owner_member_id=r.owner_member_id)
RETURNING decision.at`
