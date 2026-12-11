package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessLegacyCopy handles one captured Revision or checks the shared Core spool.
func (w *BookWorker) ProcessLegacyCopy(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeLegacyCopy) (bookdelete.CopyResult, error) {
	if purge == nil {
		return bookdelete.CopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.CopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.LegacyCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanLegacyCopy(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.Target.Kind == 0 {
		return bookdelete.CopyNoWork, err
	}

	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	result, err := purge(call, plan.Target)
	cancel()
	if ctx.Err() != nil {
		return bookdelete.CopyNoWork, ctx.Err()
	}
	if err == nil && result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
		err = bookdelete.ErrLegacyCopyUnavailable
	}
	if err != nil {
		if errors.Is(err, bookdelete.ErrLegacyCopyUnavailable) || errors.Is(err, context.DeadlineExceeded) {
			err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
		}
		return bookdelete.CopyNoWork, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishLegacyCopy(ctx, lease, plan.Target, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}
