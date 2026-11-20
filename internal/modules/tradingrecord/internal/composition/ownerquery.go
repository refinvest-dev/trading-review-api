// Package composition connects module implementations; business code consumes ports and contracts.
package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	reader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindOwnerQueries creates capabilities for this transaction scope only.
func BindOwnerQueries(pool *pgxpool.Pool, scope *database.Scope) ownerquery.Queries {
	return service.New(reader.New(pool, scope))
}
