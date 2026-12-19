package composition

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	execution "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookdeletion"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindSessionDeletion(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.Admission {
	return sessiondeletion.Bind(store.New(pool, scope))
}

// LockSessionDeletionMember takes the Auth-owned Member lock in the admission Tx.
func LockSessionDeletionMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return store.LockMember(ctx, pool, scope, owner, revision)
}

func BindReprocessingSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return store.New(pool, scope).CaptureReprocessing
}

func BindSessionDeletionExecution(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Execution {
	return deletionExecution(execution.NewSession(pool, scope))
}
