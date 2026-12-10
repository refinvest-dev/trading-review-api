package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// ProcessArtifactCopy records one captured Raw-slot or legacy artifact copy.
func (w *BookWorker) ProcessArtifactCopy(ctx context.Context, lease bookdelete.Lease, purge bookdelete.PurgeArtifactCopy) (bookdelete.CopyResult, error) {
	if purge == nil {
		return bookdelete.CopyNoWork, bookdelete.ErrInvalidArgument
	}
	if lease.Phase != bookdelete.PhaseCancellingJobs {
		return bookdelete.CopyNoWork, bookdelete.ErrPlanPhase
	}

	var plan bookdelete.ArtifactCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		var err error
		plan, err = record.PlanArtifactCopy(ctx, lease)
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
			err = bookdelete.ErrArtifactWorkspaceUnavailable
		}
		if err != nil {
			if errors.Is(err, bookdelete.ErrArtifactWorkspaceUnavailable) || errors.Is(err, context.DeadlineExceeded) {
				err = w.recordFailure(ctx, lease, bookdelete.DependencyFailure, err)
			}
			return bookdelete.CopyNoWork, err
		}
	}

	err = w.withTx(ctx, func(ctx context.Context, record bookdelete.Execution) error {
		return record.FinishArtifactCopy(ctx, lease, plan.Target, result)
	})
	if errors.Is(err, bookdelete.ErrExecutionDeadline) {
		return bookdelete.CopyNoWork, w.recordFailure(ctx, lease, bookdelete.DeadlineFailure, err)
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}
