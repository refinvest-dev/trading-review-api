package deletion

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (c *AccountCycle) cancelAndVerify(ctx context.Context, lease accountdelete.Lease) (*accountdelete.Lease, error) {
	proof, err := c.verifyNextIndependentBook(ctx, lease)
	if err != nil {
		return nil, err
	}

	runtime, err := c.worker.VerifyComputeRuntime(ctx, lease)
	if err != nil || runtime == bookdelete.ComputeRuntimeRecorded {
		return nil, err
	}
	if runtime == bookdelete.ComputeRuntimePending {
		return nil, c.cancelRuntimes(ctx, lease, proof)
	}

	copies, err := c.worker.VerifyTemporaryCopies(ctx, lease)
	if err != nil || copies == bookdelete.TemporaryCopiesRecorded {
		return nil, err
	}
	if copies == bookdelete.TemporaryCopiesPending {
		return nil, c.purgeTemporaryCopies(ctx, lease)
	}

	started, err := c.worker.BeginPrimaryPurge(ctx, lease)
	if err != nil || started != nil {
		return started, err
	}
	return nil, c.deferAccount(ctx, lease, accountWait)
}

func (c *AccountCycle) verifyNextIndependentBook(ctx context.Context, lease accountdelete.Lease) (bool, error) {
	next, err := c.worker.nextCancellationBook(ctx, lease, accountdelete.VerifyIndependentBook)
	if err != nil || next == nil {
		return false, err
	}

	_, err = c.worker.VerifyBookDependency(ctx, lease, next.ID)
	if errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		// The independent request may still lack evidence. Internal work can
		// proceed, but the Account-wide checkpoint will continue to wait.
		return false, nil
	}
	return err == nil, err
}

// cancelRuntimes asks Compute about one Run, Normalization first.
func (c *AccountCycle) cancelRuntimes(ctx context.Context, lease accountdelete.Lease, proofRecorded bool) error {
	next, err := c.worker.nextCancellationBook(ctx, lease, accountdelete.CancelInternalNormalization)
	if err != nil {
		return err
	}
	if next != nil {
		result, err := c.worker.ProcessInternalNormalization(ctx, lease, *next, c.effects.Normalization)
		if err != nil || result.Valid() {
			return err
		}
	}
	analytics, err := c.worker.ProcessAnalysisRuntime(ctx, lease, c.effects.AnalysisRuntime)
	if err != nil || analytics.Valid() {
		return err
	}
	if proofRecorded {
		return c.deferAccount(ctx, lease, time.Millisecond)
	}
	return c.deferAccount(ctx, lease, accountWait)
}

func (c *AccountCycle) purgeTemporaryCopies(ctx context.Context, lease accountdelete.Lease) error {
	next, err := c.worker.nextCancellationBook(ctx, lease, accountdelete.RemoveInternalCopy)
	if err != nil {
		return err
	}
	if next != nil {
		result, err := c.worker.ProcessInternalBookCopy(ctx, lease, *next, AccountBookCopyEffects{
			Run: c.effects.RunCopy, Session: c.effects.SessionCopy,
			Artifact: c.effects.ArtifactCopy, Revision: c.effects.LegacyCopy,
		})
		if err != nil || result != bookdelete.CopyNoWork {
			return err
		}
	}
	result, err := c.worker.CheckLegacyResultSpool(ctx, lease, c.effects.LegacyCopy)
	if err != nil || result != bookdelete.CopyNoWork {
		return err
	}
	return c.deferAccount(ctx, lease, accountWait)
}

func (w *AccountWorker) nextCancellationBook(ctx context.Context, lease accountdelete.Lease, work accountdelete.CancellationWork) (*accountdelete.InternalBook, error) {
	var book *accountdelete.InternalBook
	err := w.withTx(ctx, func(ctx context.Context, record accountdelete.Execution) error {
		var err error
		book, err = record.NextCancellationBook(ctx, lease, work)
		return err
	})
	if err != nil {
		return nil, err
	}
	return book, nil
}
