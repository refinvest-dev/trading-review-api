package tradingrecord

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewRawArtifactDeletion prepares in-process admission. lockMember must recheck
// the Raw-only authority revision and hold its Member lock in the supplied Tx.
func NewRawArtifactDeletion(
	pool *pgxpool.Pool,
	runner *database.Runner,
	lockMember func(context.Context, *database.Scope, int64, int64) error,
) (artifactdelete.Execute, error) {
	return composition.NewRawArtifactDeletion(pool, runner, lockMember)
}

// NewRawArtifactDeletionExecution prepares the in-process execution steps.
// Each step has its own transaction and can be used without an HTTP admission path.
func NewRawArtifactDeletionExecution(pool *pgxpool.Pool, runner *database.Runner) (artifactdelete.Execution, error) {
	return composition.NewRawArtifactDeletionExecution(pool, runner)
}

// PrepareRawArtifactNormalization connects one bounded Compute step. The caller
// owns scheduling and closes the client when it stops using the capability.
func PrepareRawArtifactNormalization(
	pool *pgxpool.Pool, runner *database.Runner, options NormalizationDeletionOptions,
) (artifactdelete.ProcessNormalization, func(), error) {
	return composition.PrepareRawArtifactNormalization(pool, runner, options)
}
