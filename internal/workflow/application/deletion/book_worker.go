package deletion

import (
	"context"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BookWorker claims original Book requests and reads the persisted position
// from which a later worker step can resume. Each call has its own transaction.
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
