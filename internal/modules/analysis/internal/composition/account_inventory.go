package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/outbound/postgres/accountdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindAccountInventory(pool *pgxpool.Pool, scope *database.Scope) accountdelete.CaptureInventory {
	return accountdeletion.Bind(pool, scope)
}

func BindEmptyAccountDeletion(pool *pgxpool.Pool, scope *database.Scope) accountdelete.VerifyEmptyAnalysis {
	return accountdeletion.BindEmpty(pool, scope)
}
