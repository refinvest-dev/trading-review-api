package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// PrepareRawArtifactObjects connects the adopted original to the same fenced
// Core and Go file purge that Book deletion uses. The caller owns scheduling
// and calls the returned function when it stops using the capability.
func PrepareRawArtifactObjects(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessRawObjects, func(), error) {
	execution, err := NewRawArtifactDeletionExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	original, closeFiles, err := PrepareRawObjectPurge(coreRoot, goRoot, storageID)
	if err != nil {
		return nil, nil, artifactdelete.ErrRawObjectStorageUnavailable
	}

	purge := func(ctx context.Context, target artifactdelete.RawObjectTarget) (artifactdelete.CopyResult, error) {
		result, err := original(ctx, bookdelete.RawObjectTarget{
			ArtifactID: target.ArtifactID, SessionID: target.SessionID, Role: target.Role, ObjectKey: target.ObjectKey,
		})
		return rawCopyResult(result), err
	}

	return artifactdeletion.NewRawObjectStep(execution, purge), closeFiles, nil
}
