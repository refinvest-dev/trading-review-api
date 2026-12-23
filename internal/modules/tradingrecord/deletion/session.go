package deletion

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	execution "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/bookdeletion"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/postgres/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/application/sessiondeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// BindSession supplies the Record participant of ImportSession deletion
// admission for an existing Workflow transaction.
func BindSession(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.Admission {
	return sessiondeletion.Bind(store.New(pool, scope))
}

// LockSessionMember takes the Auth-owned Member lock in the admission Tx.
func LockSessionMember(ctx context.Context, pool *pgxpool.Pool, scope *database.Scope, owner, revision int64) error {
	return store.LockMember(ctx, pool, scope, owner, revision)
}

func BindReprocessingSessionInventory(pool *pgxpool.Pool, scope *database.Scope) sessiondelete.CaptureInventory {
	return store.New(pool, scope).CaptureReprocessing
}

// BindSessionExecution supplies the Record steps of an admitted ImportSession
// deletion. A Session runs the Book deletion steps over its own one-Session
// workset, so the lease and item types are the Book ones.
func BindSessionExecution(pool *pgxpool.Pool, scope *database.Scope, runs bookdelete.AnalysisRuns) bookdelete.Execution {
	return bookExecution(execution.NewSession(pool, scope, runs))
}
