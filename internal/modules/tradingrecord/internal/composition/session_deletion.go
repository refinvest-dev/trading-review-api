package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindSessionDeletion(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.Admission {
	return sessiondeletion.Bind(store.New(pool, scope))
}

func BindReprocessingSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return store.New(pool, scope).CaptureReprocessing
}
