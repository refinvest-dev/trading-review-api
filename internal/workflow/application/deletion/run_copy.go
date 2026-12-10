package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessRunCopy processes one captured workspace whose Normalization absence
// has already been confirmed. Other copy kinds have their own evidence.
func (w *BookWorker) ProcessRunCopy(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeRunCopy) (bookdelete.CopyResult, error) {
	if purge == nil {
		return bookdelete.CopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.CopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.RunCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanRunCopy(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.RunID == "" {
		return bookdelete.CopyNoWork, err
	}

	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	if err := call.Err(); err != nil {
		cancel()
		return bookdelete.CopyNoWork, err
	}
	result, err := purge(call, plan.RunID)
	cancel()
	if ctx.Err() != nil {
		return bookdelete.CopyNoWork, ctx.Err()
	}
	if err == nil && result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
		err = bookdelete.ErrRunWorkspaceUnavailable
	}
	if err != nil {
		if errors.Is(err, bookdelete.ErrRunWorkspaceUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
		}
		return bookdelete.CopyNoWork, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishRunCopy(ctx, lease, plan.RunID, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}

	return result, nil
}
