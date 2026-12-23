package deletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/accountdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func LockAccountMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return accountdeletion.LockMember(ctx, pool, scope, owner, revision)
}

func BindAccount(pool *pgxpool.Pool, scope *database.Scope) accountdelete.Admission {
	return accountdeletion.Bind(pool, scope)
}

// BindAccountExecution supplies the Record steps of an admitted Account
// deletion. The steps call Analysis for the captured Runs inside the same
// transaction.
func BindAccountExecution(pool *pgxpool.Pool, scope *database.Scope, runs accountdelete.AnalysisRuns) accountdelete.Execution {
	return accountdeletion.BindExecution(pool, scope, runs)
}

func BindAccountBookDependencyVerification(pool *pgxpool.Pool, scope *database.Scope) accountdelete.BookDependencyVerification {
	return accountdeletion.BindBookDependencyVerification(pool, scope)
}

func BindReprocessingAccountInventory(pool *pgxpool.Pool, scope *database.Scope) accountdelete.CaptureInventory {
	return accountdeletion.BindReprocessing(pool, scope)
}
