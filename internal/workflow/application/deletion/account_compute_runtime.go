package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// VerifyComputeRuntime aggregates durable absence evidence inside one Account
// transaction. A new checkpoint yields the current lease.
func (w *AccountWorker) VerifyComputeRuntime(ctx context.Context, lease accountdelete.Lease) (bookdelete.ComputeRuntimeResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs {
		return bookdelete.ComputeRuntimePending, accountdelete.ErrInvalidArgument
	}

	var result bookdelete.ComputeRuntimeResult
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		result, err = record.VerifyComputeRuntime(ctx, lease)
		return err
	})
	if err != nil {
		return bookdelete.ComputeRuntimePending, err
	}
	return result, nil
}
