package deletion

import (
	"context"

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
	if err != nil {
		return bookdelete.NormalizationResult{}, err
	}
	if !result.Valid() {
		return bookdelete.NormalizationResult{}, bookdelete.ErrNormalizationReceipt
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishNormalization(ctx, lease, target, result)
	})
	if err != nil {
		return bookdelete.NormalizationResult{}, err
	}

	return result, nil
}
