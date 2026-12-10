package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessSessionCopy records evidence for one captured Session after its Go
// candidates are drained and its temporary paths have been checked.
func (w *BookWorker) ProcessSessionCopy(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeSessionCopy) (bookdelete.CopyResult, error) {
	if purge == nil {
		return bookdelete.CopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.CopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.SessionCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanSessionCopy(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.SessionID == 0 {
		return bookdelete.CopyNoWork, err
	}

	result := bookdelete.CopyPending
	if !plan.HasCandidates {
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		result, err = purge(call, plan.SessionID)
		cancel()
		if ctx.Err() != nil {
			return bookdelete.CopyNoWork, ctx.Err()
		}
		if err == nil && result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
			err = bookdelete.ErrSessionWorkspaceUnavailable
		}
		if err != nil {
			if errors.Is(err, bookdelete.ErrSessionWorkspaceUnavailable) || errors.Is(err, context.DeadlineExceeded) {
				err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
			}
			return bookdelete.CopyNoWork, err
		}
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishSessionCopy(ctx, lease, plan.SessionID, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}
