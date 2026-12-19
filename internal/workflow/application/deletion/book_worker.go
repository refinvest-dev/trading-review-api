package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// BookWorker claims original Book requests, or ImportSession requests under a
// Book, and coordinates their execution. The bound Record capability decides
// which. Each call has its own transaction.
type BookWorker struct {
	withTx           RunBookExecution
	withCompletionTx RunBookCompletion
}

type RunBookExecution func(context.Context, func(context.Context, bookdelete.Execution) error) error

func NewBookWorker(withTx RunBookExecution, withCompletionTx RunBookCompletion) *BookWorker {
	return &BookWorker{withTx: withTx, withCompletionTx: withCompletionTx}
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

// BeginCancellation returns the committed cancellation lease at the new version.
// After a commit error the caller may present the same original lease again.
func (w *BookWorker) BeginCancellation(ctx context.Context, lease bookdelete.Lease) (bookdelete.Lease, error) {
	if lease.Phase != bookdelete.PhaseRequested {
		return bookdelete.Lease{}, bookdelete.ErrInvalidArgument
	}

	var started bookdelete.Lease
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		started, err = record.BeginCancellation(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.Lease{}, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.Lease{}, err
	}

	return started, nil
}

func (w *BookWorker) recordFailure(ctx context.Context, lease bookdelete.Lease, kind bookdelete.ExecutionFailureKind, cause error) error {
	var decision bookdelete.FailureDecision
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		decision, err = record.RecordFailure(ctx, lease, kind)
		return err
	})
	if err != nil {
		return err
	}
	return &bookdelete.ExecutionFailure{Decision: decision, Cause: cause}
}

func (w *BookWorker) PlanNormalization(ctx context.Context, lease bookdelete.Lease, limit int) (bookdelete.NormalizationPlan, error) {
	if limit < 1 || limit > 100 {
		return bookdelete.NormalizationPlan{}, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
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
