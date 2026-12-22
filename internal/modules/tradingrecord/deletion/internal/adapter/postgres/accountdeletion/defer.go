package accountdeletion

import (
	"context"
	"math"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func (s Store) deferExecution(ctx context.Context, offered accountdelete.Lease, delay time.Duration) (accountdelete.DeferResult, error) {
	lease, err := s.lockDeferLease(ctx, offered)
	if err != nil {
		return accountdelete.DeferResult{}, err
	}
	if lease.Version != offered.Version || lease.Phase != offered.Phase {
		return accountdelete.DeferResult{}, accountdelete.ErrLeaseLost
	}
	if lease.Version == math.MaxInt64 {
		return accountdelete.DeferResult{}, accountdelete.ErrIntegrity
	}

	var result accountdelete.DeferResult
	args := append(accountLeaseIdentity(lease), delay.Milliseconds())
	err = s.scope.Scan(ctx, s.pool, deferAccountDeletion, args, &result.Failed, &result.NextAttemptAt)
	if err != nil {
		return accountdelete.DeferResult{}, leaseError(err)
	}
	return result, nil
}

func (s Store) lockDeferLease(ctx context.Context, offered accountdelete.Lease) (accountdelete.Lease, error) {
	if offered.Phase != accountdelete.PhasePurgingPrimary && offered.Phase != accountdelete.PhasePurgingObjects {
		return s.lockLease(ctx, offered)
	}
	lease, present, err := s.lockCurrentPurgeLease(ctx, offered)
	if err != nil {
		return accountdelete.Lease{}, err
	}
	if offered.Phase == accountdelete.PhasePurgingObjects {
		// A missing completion proof must still allow this retained request
		// to be deferred or closed as failed at its original deadline.
		if present {
			return accountdelete.Lease{}, accountdelete.ErrIntegrity
		}
		return lease, nil
	}
	if !present {
		if _, err := s.checkPrimaryCheckpoint(ctx, lease, false); err != nil {
			return accountdelete.Lease{}, err
		}
	}
	return lease, nil
}

// A normal wait consumes no dependency retry. At the original deadline the
// request closes with its original count, workset and access block retained.
const deferAccountDeletion = decisionTime + `,
ready AS (
    SELECT r.id, decision.at, ` + accountDeadline + ` AS deadline, ` + accountDeadline + `<=decision.at AS expired
    FROM trading_deletion_requests r CROSS JOIN decision
    WHERE ` + leaseIdentity + ` AND r.execution_lease_expires_at>decision.at
)
UPDATE trading_deletion_requests r
SET state=CASE WHEN ready.expired THEN 'FAILED' ELSE r.state END,
    failure_code=CASE WHEN ready.expired THEN 'DELETION_PARTIALLY_COMPLETED' ELSE r.failure_code END,
    version=r.version+1,updated_at=GREATEST(r.updated_at,ready.at),
    execution_lease_token=NULL,execution_lease_expires_at=NULL,
    next_attempt_at=CASE WHEN ready.expired THEN 'infinity'
        ELSE LEAST(ready.deadline,ready.at+$8::bigint*interval '1 millisecond') END
FROM ready WHERE ready.id=r.id
RETURNING ready.expired, CASE WHEN ready.expired THEN NULL ELSE r.next_attempt_at END`
