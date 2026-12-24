package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// analysisConflictHold is how long a request waits before it asks again about a Run whose identity Compute
// refuses. Nothing settles such a request but its own deadline.
const analysisConflictHold = time.Minute

// ProcessAnalysisRuntime asks Compute to remove one sent Analysis Run and releases the claim when the answer is
// recorded. A zero result with no error means no captured Run is waiting for Compute. A refused identity keeps
// the request held and returns ErrAnalysisRuntimeConflict.
func (w *BookWorker) ProcessAnalysisRuntime(
	ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeAnalysisRuntime,
) (bookdelete.AnalysisRuntimeResult, error) {
	var none bookdelete.AnalysisRuntimeResult
	if purge == nil {
		return none, bookdelete.ErrInvalidArgument
	}

	var plan bookdelete.AnalysisRuntimePlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanAnalysisRuntime(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return none, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.Target == nil {
		return none, err
	}

	result, err := purgeAnalysisRuntime(ctx, plan, lease.RequestID, lease.Generation, purge)
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	var refused error
	if errors.Is(err, bookdelete.ErrAnalysisRuntimeConflict) {
		refused, result, err = err, bookdelete.AnalysisRuntimeResult{RetryAfter: analysisConflictHold}, nil
	}
	if err != nil {
		if isAnalysisRuntimeDependencyFailure(err) {
			err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
		}
		return none, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishAnalysisRuntime(ctx, lease, *plan.Target, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return none, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return none, err
	}

	return result, refused
}

// ProcessAnalysisRuntime is the Account request's step for the sent Runs it captured, including those of Books
// that have their own request: asking twice about one Run is safe. A failure leaves the lease to expire.
func (w *AccountWorker) ProcessAnalysisRuntime(
	ctx context.Context, lease accountdelete.Lease, purge bookdelete.PurgeAnalysisRuntime,
) (bookdelete.AnalysisRuntimeResult, error) {
	var none bookdelete.AnalysisRuntimeResult
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs || purge == nil {
		return none, accountdelete.ErrInvalidArgument
	}

	var plan bookdelete.AnalysisRuntimePlan
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		plan, err = record.PlanAnalysisRuntime(ctx, lease)
		return err
	})
	if err != nil || plan.Target == nil {
		return none, err
	}

	result, err := purgeAnalysisRuntime(ctx, plan, lease.RequestID, lease.Generation, purge)
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	var refused error
	if errors.Is(err, bookdelete.ErrAnalysisRuntimeConflict) {
		refused, result, err = err, bookdelete.AnalysisRuntimeResult{RetryAfter: analysisConflictHold}, nil
	}
	if err != nil {
		return none, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		return record.FinishAnalysisRuntime(ctx, lease, *plan.Target, result)
	})
	if err != nil {
		return none, err
	}

	return result, refused
}

// purgeAnalysisRuntime calls Compute outside any transaction, no longer than the lease allows.
func purgeAnalysisRuntime(
	ctx context.Context, plan bookdelete.AnalysisRuntimePlan, requestID, generation int64,
	purge bookdelete.PurgeAnalysisRuntime,
) (bookdelete.AnalysisRuntimeResult, error) {
	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	defer cancel()
	if err := call.Err(); err != nil {
		return bookdelete.AnalysisRuntimeResult{}, err
	}

	result, err := purge(call, bookdelete.AnalysisRuntimeDeletion{
		RequestID: requestID, Generation: generation, Target: *plan.Target,
	})
	if err == nil && !result.Valid() {
		err = bookdelete.ErrAnalysisRuntimeReceipt
	}

	return result, err
}

func isAnalysisRuntimeDependencyFailure(err error) bool {
	return errors.Is(err, bookdelete.ErrAnalysisRuntimeUnavailable) ||
		errors.Is(err, bookdelete.ErrAnalysisRuntimeReceipt) ||
		errors.Is(err, context.DeadlineExceeded)
}
