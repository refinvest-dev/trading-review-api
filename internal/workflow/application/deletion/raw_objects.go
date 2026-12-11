package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessRawObject removes and verifies one retained Object outside the DB transaction.
func (w *BookWorker) ProcessRawObject(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeRawObject) (bookdelete.CopyResult, error) {
	if purge == nil {
		return bookdelete.CopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhasePurgingObjects {
		return bookdelete.CopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.RawObjectPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanRawObject(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil || plan.Target.ArtifactID == 0 {
		return bookdelete.CopyNoWork, err
	}

	result := bookdelete.CopyPending
	if plan.Ready {
		call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
		result, err = purge(call, plan.Target)
		cancel()
		if ctx.Err() != nil {
			return bookdelete.CopyNoWork, ctx.Err()
		}
		if err == nil && result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
			err = bookdelete.ErrRawObjectStorageUnavailable
		}
		if err != nil {
			if errors.Is(err, bookdelete.ErrRawObjectStorageUnavailable) || errors.Is(err, context.DeadlineExceeded) {
				err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
			}
			return bookdelete.CopyNoWork, err
		}
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishRawObject(ctx, lease, plan.Target, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}

// VerifyRawStorage records separate Object and key evidence under the current lease.
func (w *BookWorker) VerifyRawStorage(ctx context.Context, lease bookdelete.Lease) (bookdelete.RawStorageResult, error) {
	if lease.Phase != bookdelete.PhasePurgingObjects {
		return bookdelete.RawStoragePending, bookdelete.ErrPlanPhase
	}

	var result bookdelete.RawStorageResult
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		result, err = record.VerifyRawStorage(ctx, lease)
		return err
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.RawStoragePending, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.RawStoragePending, err
	}

	return result, nil
}
