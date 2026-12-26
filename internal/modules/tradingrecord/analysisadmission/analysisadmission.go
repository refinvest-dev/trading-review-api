// Package analysisadmission assembles the Record side of Analysis admission and publication
// (ADR-102). It borrows the pool and scope of its caller (ADR-0008).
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

// BindTrades supplies the trade count for an admission transaction that locked the source with Bind.
func BindTrades(pool *pgxpool.Pool, scope *database.Scope) contract.CountTrades {
	return store.New(pool, scope).CountTrades
}

// BindLatest supplies the latest analysis pointer for a publication transaction that locked the Book with Bind.
func BindLatest(pool *pgxpool.Pool, scope *database.Scope) contract.LatestAnalysis {
	return store.New(pool, scope)
}
