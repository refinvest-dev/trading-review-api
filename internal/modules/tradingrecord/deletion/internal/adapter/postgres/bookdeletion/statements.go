package bookdeletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

// kind holds what differs between the deletion scopes that run these steps.
type kind struct {
	statements

	// claim and lockRequest take the lease columns of their own scope.
	claim       string
	lockRequest string

	// lockLive locks the live rows under the already locked Account control.
	lockLive    func(context.Context, *Store, bookdelete.Lease) (ident.AccountID, error)
	primaryRows func(context.Context, *Store) (primaryRows, error)
	// keepsBook says that the Book stays, so its latest analysis pointer has to be moved.
	keepsBook bool

	// rootPresent takes the request ID.
	rootPresent string

	// The evidence queries take the request, Account, Book and owner IDs or, for
	// the retained ones, only the request ID.
	computeRuntime  string
	temporaryCopies string
	derivedEvidence string
	rawEvidence     string
}

// statements are the lease-fenced queries. Each one binds the current claim and
// the carrier that the scope's Go admission wrote.
type statements struct {
	loadCheckpoints    string
	beginCancellation  string
	readCancellation   string
	cancellationWindow string
	finishCancellation string
	beginPrimaryPurge  string
	checkPrimaryPurge  string
	finishPrimaryPurge string
	readObjectEntry    string
	beginObjectPurge   string
	rawWindow          string
	finishRawStorage   string
	complete           string
	retainedFailure    string
	recordFailure      string
}

// Keep the 24-hour live purge deadline anchored to the original request time.
// These statements run after the scope and request locks are held.
const executionDecisionTime = `WITH decision AS MATERIALIZED (SELECT clock_timestamp() AS at)`
const executionDeadline = `r.requested_at + interval '24 hours'`
const beforeExecutionDeadline = executionDeadline + ` > decision.at`

const primaryPurgePrerequisites = `CROSS JOIN LATERAL (
        SELECT count(*)=2 AS ready,max(c.verified_at) AS latest,
               COALESCE(bool_and(isfinite(c.verified_at)
                   AND c.verified_at BETWEEN r.requested_at AND LEAST(r.updated_at,decision.at)),TRUE) AS valid
        FROM trading_deletion_checkpoints c
        WHERE c.request_id=r.id AND c.component IN ('COMPUTE_RUNTIME','TEMPORARY_COPIES')
    ) evidence`

const joinPrimaryCheckpoint = `
LEFT JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'`

// The deleted root row must stay gone once PRIMARY_DATA is recorded.
const retainedCheckpoint = `
isfinite(r.requested_at) AND isfinite(r.updated_at) AND evidence.ready AND evidence.valid
AND p.request_id IS NOT NULL AND isfinite(p.verified_at)
AND p.verified_at BETWEEN evidence.latest AND LEAST(r.updated_at,decision.at)
AND NOT EXISTS (SELECT 1 FROM `

const retainedBookCheckpoint = retainedCheckpoint + `trading_books b WHERE b.id=r.target_id)`

// newStatements builds the fenced queries from the claim binding, the request
// carrier and the retained checkpoint condition of one scope. Every argument is
// static SQL of this package.
func newStatements(binding, carrier, retained string) statements {
	identity := binding + ` AND r.version=$5 AND r.state=$6`

	return statements{
		// One statement observes the current lease and its persisted progress in
		// the same snapshot. A later mutation rechecks the fence in its own Tx.
		loadCheckpoints: `
SELECT ARRAY(SELECT c.component FROM trading_deletion_checkpoints c WHERE c.request_id=r.id ORDER BY c.component),
    EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id
        AND (c.verified_at<r.requested_at OR c.verified_at>r.updated_at))
FROM trading_deletion_requests r
WHERE ` + identity + `
  AND r.execution_lease_expires_at>statement_timestamp()
  AND ` + carrier,

		beginCancellation: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='CANCELLING_JOBS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision
WHERE ` + identity + ` AND r.state='REQUESTED' AND r.completed_at IS NULL
  AND ` + carrier + `
  AND r.execution_lease_expires_at > decision.at AND ` + beforeExecutionDeadline + `
RETURNING r.version,r.state,r.execution_lease_expires_at`,

		readCancellation: executionDecisionTime + `
SELECT r.version,r.state,r.execution_lease_expires_at,r.execution_lease_expires_at>decision.at,` + beforeExecutionDeadline + `
FROM trading_deletion_requests r CROSS JOIN decision
WHERE ` + binding + ` AND $6='REQUESTED' AND r.completed_at IS NULL
  AND ((r.state='REQUESTED' AND r.version=$5) OR
       (r.state='CANCELLING_JOBS' AND r.version=$5+1))
  AND ` + carrier,

		cancellationWindow: executionDecisionTime + `
SELECT LEAST(r.execution_lease_expires_at,` + executionDeadline + `), ` + beforeExecutionDeadline + `
FROM trading_deletion_requests r CROSS JOIN decision
WHERE ` + identity + ` AND r.state='CANCELLING_JOBS' AND r.execution_lease_expires_at>decision.at
AND ` + carrier,

		finishCancellation: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN $9::bigint>0 THEN LEAST(` + executionDeadline + `,decision.at + $9 * interval '1 second')
        ELSE r.next_attempt_at END
FROM decision
WHERE ` + identity + ` AND r.state='CANCELLING_JOBS'
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + carrier + `
RETURNING decision.at`,

		// Replays accept only the exact next version under the original, active
		// token. The candidate reads the committed checkpoints after the locks.
		beginPrimaryPurge: executionDecisionTime + `,
candidate AS MATERIALIZED (
    SELECT r.id,r.version,r.state,r.execution_lease_expires_at,
           (r.execution_lease_expires_at>decision.at) IS TRUE AS active, ` + beforeExecutionDeadline + ` AS within_deadline,
           decision.at AS checked_at, evidence.ready,
           isfinite(r.requested_at) AND isfinite(r.updated_at) AND evidence.valid AS valid
    FROM trading_deletion_requests r CROSS JOIN decision
    ` + primaryPurgePrerequisites + `
    WHERE ` + binding + ` AND $6='CANCELLING_JOBS' AND r.completed_at IS NULL
      AND ((r.state='CANCELLING_JOBS' AND r.version=$5) OR
           (r.state='PURGING_PRIMARY' AND r.version=$5+1))
      AND ` + carrier + `
), entered AS (
    UPDATE trading_deletion_requests r
    SET state='PURGING_PRIMARY',version=r.version+1,updated_at=GREATEST(r.updated_at,c.checked_at)
    FROM candidate c
    WHERE r.id=c.id AND r.version=c.version AND r.state=c.state AND c.state='CANCELLING_JOBS'
      AND c.active AND c.within_deadline AND c.valid AND c.ready
    RETURNING r.version,r.state
)
SELECT COALESCE(entered.version,c.version),COALESCE(entered.state,c.state),
       c.execution_lease_expires_at,c.active,c.within_deadline,c.valid,c.ready
FROM candidate c LEFT JOIN entered ON TRUE`,

		checkPrimaryPurge: executionDecisionTime + `
SELECT ` + beforeExecutionDeadline + `,
       isfinite(r.requested_at) AND isfinite(r.updated_at)
        AND evidence.ready AND evidence.valid
        AND (p.request_id IS NULL OR (isfinite(p.verified_at)
             AND p.verified_at BETWEEN evidence.latest AND LEAST(r.updated_at,decision.at))),
       p.request_id IS NOT NULL
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + `
LEFT JOIN trading_deletion_checkpoints p ON p.request_id=r.id AND p.component='PRIMARY_DATA'
WHERE ` + identity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + carrier,

		finishPrimaryPurge: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL
FROM decision
WHERE ` + identity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + carrier + `
RETURNING decision.at`,

		readObjectEntry: executionDecisionTime + `
SELECT r.version,r.state,r.execution_lease_expires_at,` + beforeExecutionDeadline + `,
       (` + retained + `) AND
       CASE WHEN r.state='PURGING_PRIMARY' THEN d.request_id IS NULL
            ELSE d.request_id IS NOT NULL AND isfinite(d.verified_at)
                 AND d.verified_at BETWEEN p.verified_at AND LEAST(r.updated_at,decision.at) END
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
LEFT JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
WHERE ` + binding + ` AND $6='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at
  AND ((r.state='PURGING_PRIMARY' AND r.version=$5) OR (r.state='PURGING_OBJECTS' AND r.version=$5+1))
  AND ` + carrier,

		beginObjectPurge: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='PURGING_OBJECTS',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision
WHERE ` + identity + ` AND r.state='PURGING_PRIMARY' AND r.completed_at IS NULL
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + carrier + `
RETURNING r.version,r.state,r.execution_lease_expires_at,decision.at`,

		rawWindow: executionDecisionTime + `
SELECT LEAST(r.execution_lease_expires_at,` + executionDeadline + `),
       (` + retained + `)
           AND d.request_id IS NOT NULL AND isfinite(d.verified_at)
           AND d.verified_at BETWEEN p.verified_at AND LEAST(r.updated_at,decision.at),
       ` + beforeExecutionDeadline + `
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
LEFT JOIN trading_deletion_checkpoints d ON d.request_id=r.id AND d.component='DERIVED_RESULTS'
WHERE ` + identity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
    AND r.execution_lease_expires_at>decision.at AND ` + carrier,

		finishRawStorage: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN $9::bigint>0 THEN LEAST(` + executionDeadline + `,decision.at + $9 * interval '1 second')
        ELSE r.next_attempt_at END
FROM decision
WHERE ` + identity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
    AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
    AND ` + carrier + `
RETURNING decision.at`,

		complete: executionDecisionTime + `
UPDATE trading_deletion_requests r
SET state='COMPLETED',version=r.version+1,completed_at=decision.at,updated_at=decision.at,
    backup_purge_due_at=decision.at + interval '720 hours',failure_code=NULL,
    execution_lease_token=NULL,execution_lease_expires_at=NULL,next_attempt_at='infinity'
FROM decision
WHERE ` + identity + ` AND r.state='PURGING_OBJECTS' AND r.completed_at IS NULL
  AND isfinite(r.revoked_at) AND decision.at>=GREATEST(r.updated_at,r.revoked_at)
  AND r.execution_lease_expires_at>decision.at AND ` + beforeExecutionDeadline + `
  AND ` + carrier,

		retainedFailure: executionDecisionTime + `
SELECT ` + retained + `
FROM trading_deletion_requests r CROSS JOIN decision
` + primaryPurgePrerequisites + joinPrimaryCheckpoint + `
WHERE ` + identity + ` AND r.state IN ('PURGING_PRIMARY','PURGING_OBJECTS')
  AND r.completed_at IS NULL AND r.execution_lease_expires_at>decision.at
  AND ` + carrier,

		// DELETION_EXECUTION_V1 uses four bounded delays and fails on the fifth
		// dependency error. Deadline failure keeps the stored count.
		recordFailure: executionDecisionTime + `,
eligible AS (
    SELECT r.id, decision.at AS checked_at, ` + executionDeadline + ` AS deadline,
           NOT (` + beforeExecutionDeadline + `) AS expired,
           r.attempt_count = 4 AS last_attempt,
           (ARRAY[5,10,20,40])[LEAST(r.attempt_count,4)+1] AS retry_seconds
    FROM trading_deletion_requests r CROSS JOIN decision
    WHERE ` + identity + ` AND r.execution_lease_expires_at>decision.at AND r.completed_at IS NULL
      AND ` + carrier + `
      AND (NOT (` + beforeExecutionDeadline + `) OR ($9::boolean AND r.state IN ('CANCELLING_JOBS','PURGING_OBJECTS') AND r.attempt_count<5))
)
UPDATE trading_deletion_requests r
SET state=CASE WHEN eligible.expired OR eligible.last_attempt THEN 'FAILED' ELSE r.state END,
    attempt_count=CASE WHEN eligible.expired THEN r.attempt_count ELSE r.attempt_count+1 END,
    failure_code='DELETION_PARTIALLY_COMPLETED',version=r.version+1,
    updated_at=GREATEST(r.updated_at,eligible.checked_at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN eligible.expired OR eligible.last_attempt THEN 'infinity'
        ELSE LEAST(eligible.deadline,eligible.checked_at + eligible.retry_seconds * interval '1 second') END
FROM eligible WHERE r.id=eligible.id
RETURNING r.state='FAILED',
    CASE WHEN r.state='FAILED' THEN 0 ELSE EXTRACT(epoch FROM r.next_attempt_at-eligible.checked_at)*1000000 END::bigint`,
	}
}
