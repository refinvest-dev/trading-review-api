package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// PrepareRawArtifactCopies connects the captured Raw-only copies to the same
// fenced file adapters that Book deletion uses. The caller owns scheduling and
// calls the returned function when it stops using the capability.
func PrepareRawArtifactCopies(
	pool *pgxpool.Pool, runner *database.Runner, runRoot, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessCopies, func(), error) {
	execution, err := NewRawArtifactDeletionExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	run, closeRun, err := PrepareRunCopyPurge(runRoot)
	if err != nil {
		return nil, nil, artifactdelete.ErrCopyStorageUnavailable
	}
	artifact, closeArtifact, err := PrepareArtifactCopyPurge(coreRoot, goRoot, storageID)
	if err != nil {
		closeRun()
		return nil, nil, artifactdelete.ErrCopyStorageUnavailable
	}

	purge := func(ctx context.Context, target artifactdelete.CopyTarget) (artifactdelete.CopyResult, error) {
		switch target.Kind {
		case artifactdelete.CopyRun:
			result, err := run(ctx, target.RunID)
			return rawCopyResult(result), err
		case artifactdelete.CopyRawSlot, artifactdelete.CopyArtifact:
			kind := bookdelete.RawSlotCopy
			if target.Kind == artifactdelete.CopyArtifact {
				kind = bookdelete.LegacyArtifactCopy
			}
			result, err := artifact(ctx, bookdelete.ArtifactCopyTarget{
				Kind: kind, ArtifactID: target.ArtifactID, SessionID: target.SessionID,
				Role: target.Role, ObjectKey: target.ObjectKey,
			})
			return rawCopyResult(result), err
		default:
			return artifactdelete.CopyPending, artifactdelete.ErrIntegrity
		}
	}

	return artifactdeletion.NewRawCopyStep(execution, purge), func() { closeArtifact(); closeRun() }, nil
}

// Only a verified absence is recorded. Anything else keeps the request retryable.
func rawCopyResult(result bookdelete.CopyResult) artifactdelete.CopyResult {
	if result == bookdelete.CopyAbsent {
		return artifactdelete.CopyAbsent
	}
	return artifactdelete.CopyPending
}
