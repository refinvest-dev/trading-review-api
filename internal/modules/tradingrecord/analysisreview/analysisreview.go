// Package analysisreview assembles the Record facts of the Analysis result queries (ADR-106, ADR-108). It
// borrows the pool and scope of its caller (ADR-0008).
package analysisreview

import (
	"github.com/jackc/pgx/v5/pgxpool"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisreview/internal/adapter/postgres"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Bind supplies the reads for an existing query transaction.
func Bind(pool *pgxpool.Pool, scope *database.Scope) contract.Reader {
	return store.New(pool, scope)
}
