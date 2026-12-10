package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessRunCopy processes one captured workspace whose Normalization absence
// has already been confirmed. Other copy kinds have their own evidence.
func (w *BookWorker) ProcessRunCopy(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeRunCopy) (bookdelete.RunCopyResult, error) {
	if purge == nil {
		return bookdelete.RunCopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.RunCopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.RunCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanRunCopy(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.RunCopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.RunID == "" {
		return bookdelete.RunCopyNoWork, err
	}

	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	if err := call.Err(); err != nil {
		cancel()
		return bookdelete.RunCopyNoWork, err
	}
	result, err := purge(call, plan.RunID)
	cancel()
	if ctx.Err() != nil {
		return bookdelete.RunCopyNoWork, ctx.Err()
	}
	if err == nil && result != bookdelete.RunCopyPending && result != bookdelete.RunCopyAbsent {
		err = bookdelete.ErrRunWorkspaceUnavailable
	}
	if err != nil {
		if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
		}
		return bookdelete.RunCopyNoWork, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishRunCopy(ctx, lease, plan.RunID, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.RunCopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.RunCopyNoWork, err
	}

	return result, nil
}
