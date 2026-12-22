package tradingrecord

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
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
	return deletion.NewRawArtifact(pool, runner, lockMember)
}

// LockRawArtifactDeletionMember takes the Auth-owned Member lock for Raw-only
// DELETE in the supplied Tx. The function is created by Auth, not by this module.
func (m *Module) LockRawArtifactDeletionMember(ctx context.Context, scope *database.Scope, owner, revision int64) error {
	return deletion.LockRawArtifactMember(ctx, m.pool, scope, owner, revision)
}

// NewRawArtifactDeletionAuthorized prepares admission for an HTTP caller whose
// Member revision is already checked. The request ID comes from nextID, outside
// the Tx, only when replay and the live target leave a new request to store.
func NewRawArtifactDeletionAuthorized(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (artifactdelete.ExecuteAuthorized, error) {
	return deletion.NewRawArtifactAuthorized(pool, runner, nextID)
}

// NewRawArtifactDeletionHTTP prepares the isolated Raw-only DELETE handler with
// the ADR-098 delegation profile. The caller drains requests before close.
func NewRawArtifactDeletionHTTP(options OwnerQueryAdmissionOptions, execute artifactdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewRawArtifactDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}

// NewRawArtifactDeletionExecution prepares the in-process execution steps.
// Each step has its own transaction and can be used without an HTTP admission path.
func NewRawArtifactDeletionExecution(pool *pgxpool.Pool, runner *database.Runner) (artifactdelete.Execution, error) {
	return deletion.NewRawArtifactExecution(pool, runner)
}

// PrepareRawArtifactNormalization connects one bounded Compute step. The caller
// owns scheduling and closes the client when it stops using the capability.
func PrepareRawArtifactNormalization(
	pool *pgxpool.Pool, runner *database.Runner, options NormalizationDeletionOptions,
) (artifactdelete.ProcessNormalization, func(), error) {
	return deletion.PrepareRawArtifactNormalization(pool, runner, options)
}

// PrepareRawArtifactCopies connects one bounded temporary-copy step to the
// existing fenced file adapters. The caller owns scheduling and calls the
// returned function when it stops using the capability.
func PrepareRawArtifactCopies(
	pool *pgxpool.Pool, runner *database.Runner, runRoot, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessCopies, func(), error) {
	return deletion.PrepareRawArtifactCopies(pool, runner, runRoot, coreRoot, goRoot, storageID)
}

// PrepareRawArtifactObjects connects the adopted original to the fenced Core
// and Go file purge. The caller owns scheduling and calls the returned function
// when it stops using the capability.
func PrepareRawArtifactObjects(
	pool *pgxpool.Pool, runner *database.Runner, coreRoot, goRoot, storageID string,
) (artifactdelete.ProcessRawObjects, func(), error) {
	return deletion.PrepareRawArtifactObjects(pool, runner, coreRoot, goRoot, storageID)
}
