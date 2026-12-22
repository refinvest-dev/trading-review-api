package bookdeletion

import (
	"context"
	"math"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence/deletion"
)

func storeNew(ctx context.Context, store deletion.BookDeletionStore, cmd bookdelete.Command, target bookdelete.Target, id int64, counts bookdelete.RelatedCounts) (bookdelete.Receipt, error) {
	if err := cmd.Validate(); err != nil {
		return bookdelete.Receipt{}, err
	}
	owner, _ := canonicalID(cmd.OwnerID)
	bookID, _ := canonicalID(cmd.BookID)
	if id <= 0 || target.BookID != bookID || target.AccountID <= 0 ||
		target.Generation < 0 || target.Generation == math.MaxInt64 ||
		counts.AnalysisRuns < 0 || counts.ReprocessingRuns < 0 {
		return bookdelete.Receipt{}, bookdelete.ErrIntegrity
	}

	request := deletion.NewBookDeletion{
		ID: id, Owner: account.OwnerID(owner), Target: target,
		Key: cmd.Key, Fingerprint: fingerprint(cmd.BookID), Counts: counts,
	}
	if err := store.StoreNew(ctx, request); err != nil {
		return bookdelete.Receipt{}, err
	}

	saved, err := store.LoadByID(ctx, request.Owner, id)
	if err != nil {
		return bookdelete.Receipt{}, err
	}
	if !validReceipt(saved) || saved.BookID != target.BookID || saved.Generation != target.Generation+1 ||
		saved.State != "REQUESTED" || saved.Affected.SnapshotStatus != "REQUEST_TIME_SNAPSHOT" ||
		saved.Affected.AnalysisRuns != counts.AnalysisRuns || saved.Affected.ReprocessingRuns != counts.ReprocessingRuns {
		return bookdelete.Receipt{}, bookdelete.ErrIntegrity
	}

	return saved.Receipt, nil
}
