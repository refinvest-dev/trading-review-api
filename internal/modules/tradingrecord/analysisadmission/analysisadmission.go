// Package analysisadmission assembles the Record side of Analysis admission (ADR-102). It borrows
// the pool and scope of its caller (ADR-0008).
package analysisadmission

import (
	"github.com/jackc/pgx/v5/pgxpool"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission/internal/adapter/postgres"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Bind supplies the source lock for an existing admission transaction.
func Bind(pool *pgxpool.Pool, scope *database.Scope) contract.LockSource {
	return store.New(pool, scope).LockSource
}
