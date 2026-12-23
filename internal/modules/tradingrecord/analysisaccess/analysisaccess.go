// Package analysisaccess assembles the Record side of the Analysis Run queries (ADR-102). It borrows
// the pool and scope of its caller (ADR-0008).
package analysisaccess

import (
	"github.com/jackc/pgx/v5/pgxpool"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess/internal/adapter/postgres"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Bind supplies the access reads for an existing query transaction.
func Bind(pool *pgxpool.Pool, scope *database.Scope) contract.Access {
	return store.New(pool, scope)
}
