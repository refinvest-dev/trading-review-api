package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewAccountDeletionHTTP prepares the standalone handler. Auth supplies the
// Account DELETE lock function on the same primary as the admission Tx.
func NewAccountDeletionHTTP(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	withTx, err := accountDeletionTransaction(pool, runner, records.LockAccountDeletionMember)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	execute := func(ctx context.Context, cmd accountdelete.Command, revision int64) (accountdelete.Receipt, error) {
		return deletion.AdmitAuthorizedAccount(ctx, withTx, nextID, cmd, revision)
	}
	return tradingrecord.NewAccountDeletionHTTP(options, execute)
}
