package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/outbound/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return bookdeletion.New(pool, scope).Capture
}

func BindEmptyBookDeletion(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return bookdeletion.New(pool, scope).VerifyEmptyBookDeletion
}

func BindCompletedBookVerification(pool *pgxpool.Pool, scope *database.Scope) bookdelete.VerifyCompletedBook {
	return bookdeletion.New(pool, scope).VerifyCompletedBook
}
