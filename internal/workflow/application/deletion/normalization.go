package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessNormalization runs one item and releases the claim when its result is
// recorded. A zero result with no error means the plan had no pending Run.
func (w *BookWorker) ProcessNormalization(
	ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeNormalization,
) (bookdelete.NormalizationResult, error) {
	if purge == nil {
		return bookdelete.NormalizationResult{}, bookdelete.ErrInvalidArgument
	}

	plan, err := w.PlanNormalization(ctx, lease, 1)
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.NormalizationResult{}, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || len(plan.Targets) == 0 {
		return bookdelete.NormalizationResult{}, err
	}

	target := plan.Targets[0]
	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	if err := call.Err(); err != nil {
		cancel()
		return bookdelete.NormalizationResult{}, err
	}
	result, err := purge(call, bookdelete.NormalizationDeletion{
		RequestID: plan.RequestID, Generation: plan.Generation, Target: target,
	})
	cancel()
	if ctx.Err() != nil {
		return bookdelete.NormalizationResult{}, ctx.Err()
	}
	if err == nil && !result.Valid() {
		err = bookdelete.ErrNormalizationReceipt
	}
	if err != nil {
		if isNormalizationDependencyFailure(err) {
			err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
		}
		return bookdelete.NormalizationResult{}, err
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishNormalization(ctx, lease, target, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.NormalizationResult{}, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.NormalizationResult{}, err
	}

	return result, nil
}

func isNormalizationDependencyFailure(err error) bool {
	return errors.Is(err, bookdelete.ErrNormalizationUnavailable) ||
		errors.Is(err, bookdelete.ErrNormalizationReceipt) ||
		errors.Is(err, bookdelete.ErrNormalizationConflict) ||
		errors.Is(err, context.DeadlineExceeded)
}
