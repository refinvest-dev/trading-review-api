package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// VerifyComputeRuntime aggregates persisted Compute absence evidence under the Book lease.
func (w *BookWorker) VerifyComputeRuntime(ctx context.Context, lease bookdelete.Lease) (bookdelete.ComputeRuntimeResult, error) {
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.ComputeRuntimePending, bookdelete.ErrPlanPhase
	}

	var result bookdelete.ComputeRuntimeResult
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		result, err = record.VerifyComputeRuntime(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.ComputeRuntimePending, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	return result, nil
}
