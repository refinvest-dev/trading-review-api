// Package deletion assembles the Analysis side of Account, Book and ImportSession
// deletion. Each function borrows the pool and scope of its caller (ADR-0008).
package deletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion/internal/adapter/compute"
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

// BindBookRuns supplies what the Book deletion steps ask of Analysis.
func BindBookRuns(pool *pgxpool.Pool, scope *database.Scope) bookdelete.AnalysisRuns {
	return bookdeletion.New(pool, scope).Runs()
}

// BindBookAbsence confirms at completion that the Book has no Run left.
func BindBookAbsence(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return bookdeletion.New(pool, scope).VerifyAbsent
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

// BindAccountRuns supplies what the Account deletion steps ask of Analysis.
func BindAccountRuns(pool *pgxpool.Pool, scope *database.Scope) accountdelete.AnalysisRuns {
	return accountdeletion.BindRuns(pool, scope)
}

func BindSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return sessiondeletion.Bind(pool, scope)
}

// BindSessionRuns supplies what the Session deletion steps ask of Analysis.
func BindSessionRuns(pool *pgxpool.Pool, scope *database.Scope) bookdelete.AnalysisRuns {
	return sessiondeletion.Runs(pool, scope)
}

// BindSessionAbsence confirms at completion that the Session has no Run left.
func BindSessionAbsence(pool *pgxpool.Pool, scope *database.Scope) func(context.Context, bookdelete.Lease) error {
	return sessiondeletion.Runs(pool, scope).VerifyAbsent
}

type RuntimeOptions = compute.Options

// PrepareRuntimePurge builds the client that removes a sent Run from Compute. The caller closes it.
func PrepareRuntimePurge(options RuntimeOptions) (bookdelete.PurgeAnalysisRuntime, func(), error) {
	client, err := compute.New(options)
	if err != nil {
		return nil, nil, err
	}

	return client.Purge, client.Close, nil
}
