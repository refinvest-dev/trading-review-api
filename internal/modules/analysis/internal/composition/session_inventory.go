package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/outbound/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return sessiondeletion.Bind(pool, scope)
}

func BindEmptySessionDeletion(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return sessiondeletion.VerifyEmpty(pool, scope)
}
