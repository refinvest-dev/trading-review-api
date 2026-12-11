package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BeginObjectPurge confirms derived results and returns the committed next phase.
func (w *BookWorker) BeginObjectPurge(ctx context.Context, lease bookdelete.Lease) (*bookdelete.Lease, error) {
	if lease.Phase != bookdelete.PhasePurgingPrimary {
		return nil, bookdelete.ErrPlanPhase
	}

	var started *bookdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		started, err = record.BeginObjectPurge(ctx, lease)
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
