// Package deletion assembles the Analysis side of Account, Book and ImportSession
// deletion. Each function borrows the pool and scope of its caller (ADR-0008).
package deletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/accountdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return bookdeletion.New(pool, scope).Capture
}

func BindEmptyBook(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return bookdeletion.New(pool, scope).VerifyEmptyBookDeletion
}

func BindCompletedBookVerification(pool *pgxpool.Pool, scope *database.Scope) bookdelete.VerifyCompletedBook {
	return bookdeletion.New(pool, scope).VerifyCompletedBook
}

func BindAccountInventory(pool *pgxpool.Pool, scope *database.Scope) accountdelete.CaptureInventory {
	return accountdeletion.Bind(pool, scope)
}

func BindEmptyAccount(pool *pgxpool.Pool, scope *database.Scope) accountdelete.VerifyEmptyAnalysis {
	return accountdeletion.BindEmpty(pool, scope)
}

func BindSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return sessiondeletion.Bind(pool, scope)
}

func BindEmptySession(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return sessiondeletion.VerifyEmpty(pool, scope)
}
