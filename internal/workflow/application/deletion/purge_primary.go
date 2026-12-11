package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// PurgePrimary removes Book-owned rows and records their absence atomically.
func (w *BookWorker) PurgePrimary(ctx context.Context, lease bookdelete.Lease) (bookdelete.PrimaryPurgeResult, error) {
	if lease.Phase != bookdelete.PhasePurgingPrimary {
		return bookdelete.PrimaryPurgeUnconfirmed, bookdelete.ErrPlanPhase
	}

	var result bookdelete.PrimaryPurgeResult
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		result, err = record.PurgePrimary(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.PrimaryPurgeUnconfirmed, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.PrimaryPurgeUnconfirmed, err
	}

	return result, nil
}
