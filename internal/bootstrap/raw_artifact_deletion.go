package bootstrap

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// prepareRawArtifactDeletionLoop borrows the Worker's pool and Runner. The
// returned loop owns the Compute client and file adapters and closes them.
func prepareRawArtifactDeletionLoop(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.DeletionWorker,
) (*deletionLoop, error) {
	execute, err := recorddeletion.NewRawArtifactExecution(pool, runner)
	if err != nil {
		return nil, err
	}
	roots, err := readDeletionComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return nil, err
	}

	var closes []func()
	closeAll := func() {
		for i := len(closes) - 1; i >= 0; i-- {
			closes[i]()
		}
	}
	prepared := false
	defer func() {
		if !prepared {
			closeAll()
		}
	}()

	normalize, closeStep, err := recorddeletion.PrepareRawArtifactNormalization(pool, runner, recorddeletion.NormalizationOptions{
		Origin: settings.ComputeOrigin, RootCAs: roots, Timeout: settings.ComputeTimeout,
		Credential: func(context.Context) (string, error) { return settings.ComputeKey, nil },
	})
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeStep)
	copies, closeStep, err := recorddeletion.PrepareRawArtifactCopies(
		pool, runner, settings.CoreWorkspaceRoot, settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeStep)
	objects, closeStep, err := recorddeletion.PrepareRawArtifactObjects(
		pool, runner, settings.CoreRawRoot, settings.GoRawRoot, settings.StorageID)
	if err != nil {
		return nil, err
	}
	closes = append(closes, closeStep)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	prepared = true
	cycle := deletion.NewRawArtifactCycle(execute, normalize, copies, objects)
	return newDeletionLoop("raw_artifact_deletion", settings, cycle.Tick, closeAll), nil
}
