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
