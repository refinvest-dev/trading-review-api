package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type AccountBookCopyEffects struct {
	Run      bookdelete.PurgeRunCopy
	Session  bookdelete.PurgeSessionCopy
	Artifact bookdelete.PurgeArtifactCopy
	Revision bookdelete.PurgeLegacyCopy
}

// ProcessInternalBookCopy handles one ready copy. A committed result yields the
// lease. CopyNoWork preserves it so the caller can try another Book or stage.
func (w *AccountWorker) ProcessInternalBookCopy(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook, effects AccountBookCopyEffects,
) (bookdelete.CopyResult, error) {
	if book.ID <= 0 || book.Generation < 0 || effects.Run == nil || effects.Session == nil ||
		effects.Artifact == nil || effects.Revision == nil {
		return bookdelete.CopyNoWork, accountdelete.ErrInvalidArgument
	}

	return w.processTemporaryCopy(ctx, lease, book, func(ctx context.Context, target accountdelete.TemporaryCopyTarget) (bookdelete.CopyResult, error) {
		switch target.Kind {
		case accountdelete.RunCopy:
			return effects.Run(ctx, target.ID)
		case accountdelete.SessionCopy:
			return effects.Session(ctx, target.Session)
		case accountdelete.RawSlotCopy, accountdelete.ArtifactCopy:
			return effects.Artifact(ctx, target.Artifact)
		case accountdelete.RevisionCopy:
			return effects.Revision(ctx, bookdelete.LegacyCopyTarget{Kind: bookdelete.LegacyRevisionFiles, RevisionID: target.ID})
		default:
			return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
		}
	})
}

// CheckLegacyResultSpool uses the shared, read-only legacy spool check once
// for this Account request.
func (w *AccountWorker) CheckLegacyResultSpool(
	ctx context.Context, lease accountdelete.Lease, check bookdelete.PurgeLegacyCopy,
) (bookdelete.CopyResult, error) {
	if check == nil {
		return bookdelete.CopyNoWork, accountdelete.ErrInvalidArgument
	}
	return w.processTemporaryCopy(ctx, lease, accountdelete.InternalBook{},
		func(ctx context.Context, target accountdelete.TemporaryCopyTarget) (bookdelete.CopyResult, error) {
			if target.Kind != accountdelete.LegacySpool {
				return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
			}
			return check(ctx, bookdelete.LegacyCopyTarget{Kind: bookdelete.LegacyResultSpool})
		})
}

func (w *AccountWorker) processTemporaryCopy(
	ctx context.Context, lease accountdelete.Lease, book accountdelete.InternalBook,
	purge func(context.Context, accountdelete.TemporaryCopyTarget) (bookdelete.CopyResult, error),
) (bookdelete.CopyResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs {
		return bookdelete.CopyNoWork, accountdelete.ErrInvalidArgument
	}

	var plan accountdelete.TemporaryCopyPlan
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		plan, err = record.PlanTemporaryCopy(ctx, lease, book)
		return err
	})
	if err != nil || plan.Target.Kind == "" {
		return bookdelete.CopyNoWork, err
	}

	call, cancel := context.WithDeadline(ctx, plan.ExecuteBefore)
	defer cancel()
	if err := call.Err(); err != nil {
		return bookdelete.CopyNoWork, err
	}
	result, err := purge(call, plan.Target)
	cancel()
	if ctx.Err() != nil {
		return bookdelete.CopyNoWork, ctx.Err()
	}
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	if result != bookdelete.CopyPending && result != bookdelete.CopyAbsent {
		return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
	}

	err = w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		return record.FinishTemporaryCopy(ctx, lease, book, plan.Target, result)
	})
	if err != nil {
		return bookdelete.CopyNoWork, err
	}
	return result, nil
}

func (w *AccountWorker) VerifyTemporaryCopies(ctx context.Context, lease accountdelete.Lease) (bookdelete.TemporaryCopiesResult, error) {
	if !validAccountLease(lease) || lease.Phase != accountdelete.PhaseCancellingJobs {
		return bookdelete.TemporaryCopiesPending, accountdelete.ErrInvalidArgument
	}

	var result bookdelete.TemporaryCopiesResult
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		result, err = record.VerifyTemporaryCopies(ctx, lease)
		return err
	})
	if err != nil {
		return bookdelete.TemporaryCopiesPending, err
	}
	return result, nil
}
