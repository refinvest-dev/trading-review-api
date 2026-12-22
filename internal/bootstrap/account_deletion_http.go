package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewAccountDeletionHTTP prepares the standalone handler. Auth supplies the
// Account DELETE lock function on the same primary as the admission Tx.
func NewAccountDeletionHTTP(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	execute, err := newAccountDeletionExecute(pool, runner, nextID)
	if err != nil {
		return nil, nil, err
	}
	return tradingrecord.NewAccountDeletionHTTP(options, execute)
}

func newAccountDeletionExecute(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (accountdelete.ExecuteAuthorized, error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, owneradmission.ErrConfig
	}
	withTx, err := accountDeletionTransaction(pool, runner, func(ctx context.Context, scope *database.Scope, owner, revision int64) error {
		return recorddeletion.LockAccountMember(ctx, pool, scope, owner, revision)
	})
	if err != nil {
		return nil, owneradmission.ErrConfig
	}
	return func(ctx context.Context, cmd accountdelete.Command, revision int64) (accountdelete.Receipt, error) {
		return deletion.AdmitAuthorizedAccount(ctx, withTx, nextID, cmd, revision)
	}, nil
}
