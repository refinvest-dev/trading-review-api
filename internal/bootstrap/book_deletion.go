package bootstrap

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewBookDeletionAdmission binds the in-process deletion participants to one transaction.
func NewBookDeletionAdmission(pool *pgxpool.Pool, runner *database.Runner) (deletion.AdmitBookFunc, error) {
	if pool == nil || runner == nil {
		return nil, bookdelete.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}
	analyses, err := analysis.New(pool)
	if err != nil {
		return nil, err
	}

	run := func(ctx context.Context, admit func(context.Context, deletion.BookParticipants) error) error {
		return runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return admit(ctx, deletion.BookParticipants{
				Record:              records.BindBookDeletion(scope),
				CaptureReprocessing: records.BindReprocessingBookInventory(scope),
				CaptureAnalysis:     analyses.BindBookInventory(scope),
			})
		})
	}

	return func(ctx context.Context, cmd bookdelete.Command, revision, newID int64) (bookdelete.Receipt, error) {
		return deletion.AdmitBook(ctx, run, cmd, revision, newID)
	}, nil
}
