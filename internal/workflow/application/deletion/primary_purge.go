package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BeginPrimaryPurge returns the committed lease at its new phase and version.
// A nil lease and nil error leave the current lease available to collect evidence.
func (w *BookWorker) BeginPrimaryPurge(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return nil, bookdelete.ErrPlanPhase
	}

	var started *bookdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		started, err = record.BeginPrimaryPurge(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return nil, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return nil, err
	}

	return started, nil
}
