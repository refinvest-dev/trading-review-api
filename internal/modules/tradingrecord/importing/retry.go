package importing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewRetrier binds the admission of RetryTradingImportSession (ADR-110) to the transaction Runner. Like NewValidator
// it installs no route and no Worker, and the caller supplies an owner and a Member revision already verified from a
// signed delegation. It takes no result pair: a retry keeps the pair of the Run it follows.
func NewRetrier(pool *pgxpool.Pool, runner *database.Runner, options RunOptions) (importretry.Execute, error) {
	if pool == nil || runner == nil {
		return nil, importretry.ErrUnavailable
	}
	supports, err := options.supports()
	if err != nil {
		return nil, err
	}
	retry, delivery := options.policies()

	run := func(ctx context.Context, owner ident.OwnerID, revision int64, fn func(context.Context, port.ImportRetryStore) error) error {
		return runAdmission(ctx, pool, runner, importretry.ErrOutcomeUnknown, func(ctx context.Context, scope *database.Scope) error {
			if err := store.LockRetryMember(ctx, pool, scope, int64(owner), revision); err != nil {
				return err
			}
			return fn(ctx, store.RetryStore{Store: store.New(pool, scope)})
		})
	}
	retrier, err := service.NewRetrier(run, supports, retry, delivery, time.Now, newRunIDs)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, cmd importretry.Command) (importsession.SessionView, error) {
		return retrier.Execute(ctx, cmd)
	}, nil
}
