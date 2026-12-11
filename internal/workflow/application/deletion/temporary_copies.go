package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// VerifyTemporaryCopies aggregates persisted local evidence under the Book lease.
func (w *BookWorker) VerifyTemporaryCopies(ctx context.Context, lease bookdelete.Lease) (bookdelete.TemporaryCopiesResult, error) {
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.TemporaryCopiesPending, bookdelete.ErrPlanPhase
	}

	var result bookdelete.TemporaryCopiesResult
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		result, err = record.VerifyTemporaryCopies(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.TemporaryCopiesPending, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	return result, nil
}
