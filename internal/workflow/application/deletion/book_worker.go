package deletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BookWorker claims original Book requests, reads the persisted position,
// and prepares bounded execution plans. Each call has its own transaction.
type BookWorker struct {
	withTx RunBookExecution
}

type RunBookExecution func(context.Context, func(context.Context, bookdelete.Execution) error) error

func NewBookWorker(withTx RunBookExecution) *BookWorker {
	return &BookWorker{withTx: withTx}
}

func (w *BookWorker) Claim(ctx context.Context, leaseFor time.Duration) (*bookdelete.Lease, error) {
	if leaseFor <= 0 || leaseFor%time.Millisecond != 0 {
		return nil, bookdelete.ErrInvalidArgument
	}

	var lease *bookdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		lease, err = record.Claim(ctx, leaseFor)
		return err
	})
	if err != nil {
		return nil, err
	}

	return lease, nil
}

func (w *BookWorker) LoadCheckpoints(ctx context.Context, lease bookdelete.Lease) ([]string, error) {
	var checkpoints []string
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		checkpoints, err = record.LoadCheckpoints(ctx, lease)
		return err
	})
	if err != nil {
		return nil, err
	}

	return checkpoints, nil
}

func (w *BookWorker) PlanNormalization(ctx context.Context, lease bookdelete.Lease, limit int) (bookdelete.NormalizationPlan, error) {
	if limit < 1 || limit > 100 {
		return bookdelete.NormalizationPlan{}, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != "CANCELLING_JOBS" {
		return bookdelete.NormalizationPlan{}, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.NormalizationPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanNormalization(ctx, lease, limit)
		return err
	})
	if err != nil {
		return bookdelete.NormalizationPlan{}, err
	}

	return plan, nil
}
