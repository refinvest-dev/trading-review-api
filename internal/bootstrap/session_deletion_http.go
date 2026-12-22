package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewSessionDeletionHTTP prepares the standalone handler. Auth supplies the
// ImportSession DELETE Member lock function on the same primary as the admission Tx.
func NewSessionDeletionHTTP(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	execute, err := newSessionDeletionExecute(pool, runner, nextID)
	if err != nil {
		return nil, nil, err
	}

	return tradingrecord.NewSessionDeletionHTTP(options, execute)
}

func newSessionDeletionExecute(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (sessiondelete.ExecuteAuthorized, error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, owneradmission.ErrConfig
	}
	execute, err := NewSessionDeletionAdmission(pool, runner, func(ctx context.Context, scope *database.Scope, owner, revision int64) error {
		return recorddeletion.LockSessionMember(ctx, pool, scope, owner, revision)
	}, nextID)
	if err != nil {
		return nil, owneradmission.ErrConfig
	}

	return execute, nil
}
