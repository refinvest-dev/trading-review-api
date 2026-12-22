package accountdeletion

const advanceAccountObjectPurge = decisionTime + `
UPDATE trading_deletion_requests r
SET state='PURGING_OBJECTS',version=r.version+1,updated_at=decision.at
FROM decision
WHERE ` + leaseIdentity + ` AND r.state='PURGING_PRIMARY' AND ` + accountCompletionWindow + `
RETURNING r.version,r.state,decision.at`

const recordDelegatedAccountCheckpoints = `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
VALUES ($1,'DERIVED_RESULTS',$2),($1,'RAW_OBJECTS',$2),($1,'RAW_KEYS',$2)`

const completeAccountDeletion = decisionTime + `
UPDATE trading_deletion_requests r
SET state='COMPLETED',version=r.version+1,completed_at=decision.at,updated_at=decision.at,
    backup_purge_due_at=decision.at+interval '720 hours',failure_code=NULL,
    execution_lease_token=NULL,execution_lease_expires_at=NULL,next_attempt_at='infinity'
FROM decision
WHERE ` + leaseIdentity + ` AND r.state='PURGING_OBJECTS' AND ` + accountCompletionWindow

const accountCompletionWindow = `
    r.execution_lease_expires_at>decision.at AND ` + accountDeadline + `>decision.at
    AND decision.at>=r.updated_at AND ` + accountExecutionCarrier
