package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type BookCompletionParticipants struct {
	CompleteRecord      func(context.Context, bookdelete.Lease) (bool, error)
	VerifyAnalysisEmpty func(context.Context, bookdelete.Lease) error
}

type RunBookCompletion func(context.Context, func(context.Context, BookCompletionParticipants) error) error

// Complete commits the terminal state only when both participants verify the
// retained request. A false result without an error leaves its lease in place.
func (w *BookWorker) Complete(ctx context.Context, lease bookdelete.Lease) (bool, error) {
	if lease.Phase != bookdelete.PhasePurgingObjects {
		return false, bookdelete.ErrPlanPhase
	}

	var completed bool
	err := w.withCompletionTx(ctx, func(ctx context.Context, scope BookCompletionParticipants) error {
		var err error
		completed, err = scope.CompleteRecord(ctx, lease)
		if err != nil || !completed {
			return err
		}

		// The Record CAS holds the request lock. If Analysis cannot prove its
		// coverage, the tentative state and lease release both roll back.
		return scope.VerifyAnalysisEmpty(ctx, lease)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return false, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return false, err
	}

	return completed, nil
}
