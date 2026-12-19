package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/outbound/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return sessiondeletion.Bind(pool, scope)
}
