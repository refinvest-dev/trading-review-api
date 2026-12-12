package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessInternalNormalization processes at most one Run for a captured Book.
// A committed result releases the lease. An empty result leaves the lease
// available to the caller and makes no statement about other cleanup components.
func (w *AccountWorker) ProcessInternalNormalization(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook, purge bookdelete.PurgeNormalization,
) (bookdelete.NormalizationResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs ||
		book.ID <= 0 || book.Generation < 0 || purge == nil {
		return bookdelete.NormalizationResult{}, accountdelete.ErrInvalidArgument
	}

	var plan accountdelete.InternalNormalizationPlan
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		plan, err = record.PlanInternalNormalization(ctx, lease, book)
		return err
	})
	if err != nil || plan.Target == nil {
		return bookdelete.NormalizationResult{}, err
	}

	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	defer cancel()
	if err := call.Err(); err != nil {
		return bookdelete.NormalizationResult{}, err
	}
	result, err := purge(call, bookdelete.NormalizationDeletion{
		RequestID: lease.RequestID, Generation: lease.Generation, Target: *plan.Target,
	})
	cancel()
	if ctx.Err() != nil {
		return bookdelete.NormalizationResult{}, ctx.Err()
	}
	if err != nil {
		return bookdelete.NormalizationResult{}, err
	}
	if !result.Valid() {
		return bookdelete.NormalizationResult{}, bookdelete.ErrNormalizationReceipt
	}

	err = w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		return record.FinishInternalNormalization(ctx, lease, book, *plan.Target, result)
	})
	if err != nil {
		return bookdelete.NormalizationResult{}, err
	}

	return result, nil
}
