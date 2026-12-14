package composition

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/accountdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func LockAccountDeletionMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return accountdeletion.LockMember(ctx, pool, scope, owner, revision)
}

func BindAccountDeletion(pool *pgxpool.Pool, scope *database.Scope) accountdelete.Admission {
	return accountdeletion.Bind(pool, scope)
}

func BindAccountDeletionExecution(pool *pgxpool.Pool, scope *database.Scope) accountdelete.Execution {
	return accountdeletion.BindExecution(pool, scope)
}

func BindAccountBookDependencyVerification(pool *pgxpool.Pool, scope *database.Scope) accountdelete.BookDependencyVerification {
	return accountdeletion.BindBookDependencyVerification(pool, scope)
}

func BindReprocessingAccountInventory(pool *pgxpool.Pool, scope *database.Scope) accountdelete.CaptureInventory {
	return accountdeletion.BindReprocessing(pool, scope)
}
