package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	dbStore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func PrepareRawUploadRecovery(ctx context.Context, pool *pgxpool.Pool, runner *database.Runner,
	root, storageID string) (importartifact.RecoverCandidates, func() error, error) {
	if pool == nil || runner == nil {
		return nil, nil, importartifact.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	files, err := rawlocal.OpenRecovery(root, storageID)
	if err != nil {
		return nil, nil, err
	}
	journal := dbStore.NewRawCandidateJournal(pool, runner, files.StorageID())
	if err := journal.CheckRecovery(ctx); err != nil {
		_ = files.Close()
		return nil, nil, err
	}

	recovery := service.NewCandidateRecovery(journal, files)
	return recovery.ScheduledBatches(), files.Close, nil
}
