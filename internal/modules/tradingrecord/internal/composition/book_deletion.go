package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func BindBookDeletion(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Admission {
	return bookdeletion.Bind(store.New(pool, scope))
}

func BindReprocessingBookInventory(pool *pgxpool.Pool, scope *database.Scope) bookdelete.CaptureBookInventory {
	return store.New(pool, scope).CaptureReprocessing
}

func BindBookDeletionExecution(pool *pgxpool.Pool, scope *database.Scope) bookdelete.Execution {
	execution := store.New(pool, scope)
	return bookdelete.Execution{
		Claim:             execution.Claim,
		LoadCheckpoints:   execution.LoadCheckpoints,
		BeginCancellation: execution.BeginCancellation,
		PlanNormalization: execution.PlanNormalization,
	}
}
