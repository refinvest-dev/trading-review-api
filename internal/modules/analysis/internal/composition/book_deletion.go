package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/outbound/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return bookdeletion.New(pool, scope).Capture
}
