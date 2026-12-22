package accountdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func (s Store) beginPrimaryPurge(ctx context.Context, offered accountdelete.Lease) (*accountdelete.Lease, error) {
	if offered.Phase != accountdelete.PhaseCancellingJobs && offered.Phase != accountdelete.PhasePurgingPrimary {
		return nil, accountdelete.ErrInvalidArgument
	}
	if _, err := s.scope.Exec(ctx, s.pool, "SET LOCAL row_security=off"); err != nil {
		return nil, unavailable(err)
	}

	current, err := s.lockLease(ctx, offered)
	if err != nil {
		return nil, err
	}
	if !matchPrimaryPurgeLease(offered, current) {
		return nil, accountdelete.ErrLeaseLost
	}
	if _, err := s.executionWindow(ctx, current); err != nil {
		return nil, err
	}

	if current.Phase == accountdelete.PhasePurgingPrimary {
		state, err := s.internalBookPrimaryState(ctx, current)
		if err != nil {
			return nil, err
		}
		if state.recorded {
			if _, err := s.checkPrimaryCheckpoint(ctx, current, true); err != nil {
				return nil, err
			}
			if err := s.verifyRetainedInternalPrimary(ctx, current); err != nil {
				return nil, err
			}
			if _, err := s.executionWindow(ctx, current); err != nil {
				return nil, err
			}
			return &current, nil
		}
	}

	runtime, err := s.readCancellationCheckpoint(ctx, current, accountComputeRuntime, computeRuntimeComponent)
	if err != nil {
		return nil, err
	}
	copies, err := s.readCancellationCheckpoint(ctx, current, accountTemporaryCopies, temporaryCopiesComponent)
	if err != nil {
		return nil, err
	}
	if _, err := s.executionWindow(ctx, current); err != nil {
		return nil, err
	}

	if !runtime.recorded || !copies.recorded {
		if current.Phase == accountdelete.PhasePurgingPrimary {
			return nil, accountdelete.ErrIntegrity
		}
		return nil, nil
	}
	if current.Phase == accountdelete.PhasePurgingPrimary {
		return &current, nil
	}
	if current.Version == math.MaxInt64 {
		return nil, accountdelete.ErrIntegrity
	}

	started := current
	err = s.scope.Scan(ctx, s.pool, advanceAccountPrimaryPurge, accountLeaseIdentity(current),
		&started.Version, &started.Phase)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, windowErr := s.executionWindow(ctx, current); windowErr != nil {
			return nil, windowErr
		}
	}
	if err != nil {
		return nil, leaseError(err)
	}
	return &started, nil
}

func matchPrimaryPurgeLease(offered, current accountdelete.Lease) bool {
	if offered.Phase == current.Phase && offered.Version == current.Version {
		return true
	}
	// Recover an unknown commit only for the next version of the same token.
	return offered.Phase == accountdelete.PhaseCancellingJobs && current.Phase == accountdelete.PhasePurgingPrimary &&
		offered.Version < math.MaxInt64 && current.Version == offered.Version+1
}

const advanceAccountPrimaryPurge = decisionTime + `
UPDATE trading_deletion_requests r
SET state='PURGING_PRIMARY',version=r.version+1,updated_at=GREATEST(r.updated_at,decision.at)
FROM decision WHERE ` + leaseIdentity + ` AND r.state='CANCELLING_JOBS'
    AND r.execution_lease_expires_at>decision.at AND ` + accountDeadline + `>decision.at
RETURNING r.version,r.state`
