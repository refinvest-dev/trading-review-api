package deletion

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

type BookParticipants struct {
	Record              bookdelete.Admission
	CaptureAnalysis     bookdelete.CaptureBookInventory
	CaptureReprocessing bookdelete.CaptureBookInventory
}

// RunBookAdmission binds all participants to one transaction and returns after commit or rollback.
type RunBookAdmission func(context.Context, func(context.Context, BookParticipants) error) error

type AdmitBookFunc func(ctx context.Context, cmd bookdelete.Command, revision, newID int64) (bookdelete.Receipt, error)

// AdmitBook takes a Snowflake candidate allocated outside the transaction.
// Replay uses the original receipt and does not require a candidate ID.
func AdmitBook(ctx context.Context, run RunBookAdmission, cmd bookdelete.Command, revision, newID int64) (bookdelete.Receipt, error) {
	var receipt bookdelete.Receipt
	err := run(ctx, func(ctx context.Context, participants BookParticipants) error {
		prepared, err := PrepareBook(ctx, participants.Record, cmd, revision)
		if err != nil {
			return err
		}
		if prepared.Existing != nil {
			receipt = *prepared.Existing
			return nil
		}
		if newID <= 0 || participants.CaptureAnalysis == nil || participants.CaptureReprocessing == nil ||
			participants.Record.StoreNew == nil {
			return bookdelete.ErrUnavailable
		}

		target := *prepared.Target
		// Reprocessing is owned by Record. Acquire its inventory before participating through Analysis.
		reprocessing, err := participants.CaptureReprocessing(ctx, cmd, target)
		if err != nil {
			return err
		}
		analysis, err := participants.CaptureAnalysis(ctx, cmd, target)
		if err != nil {
			return err
		}
		if reprocessing.Count < 0 || analysis.Count < 0 || reprocessing.Persist == nil || analysis.Persist == nil {
			return bookdelete.ErrIntegrity
		}

		counts := bookdelete.RelatedCounts{AnalysisRuns: analysis.Count, ReprocessingRuns: reprocessing.Count}
		saved, err := participants.Record.StoreNew(ctx, cmd, target, newID, counts)
		if err != nil {
			return err
		}
		if err := reprocessing.Persist(ctx, saved); err != nil {
			return err
		}
		if err := analysis.Persist(ctx, saved); err != nil {
			return err
		}

		receipt = saved
		return nil
	})
	if err != nil {
		return bookdelete.Receipt{}, err
	}

	return receipt, nil
}
