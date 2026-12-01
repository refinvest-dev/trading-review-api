package composition

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewImportSessionQuery(pool *pgxpool.Pool, runner *database.Runner, now func() time.Time) (importsession.Get, error) {
	if pool == nil || runner == nil || now == nil {
		return nil, importsession.ErrUnavailable
	}

	get := app.NewGetSession(func(ctx context.Context, owner account.OwnerID, session importing.ID) (importsession.SessionView, error) {
		var view importsession.SessionView
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var err error
			view, err = store.NewSessionReader(pool, scope).GetByID(ctx, owner, session, now())
			return err
		})
		switch {
		case err == nil:
			return view, nil
		case errors.Is(err, database.ErrRollbackCleanup):
			return importsession.SessionView{}, importsession.ErrUnavailable
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
			errors.Is(err, importsession.ErrNotFound), errors.Is(err, importsession.ErrDeleted),
			errors.Is(err, importsession.ErrIntegrity):
			return importsession.SessionView{}, err
		default:
			return importsession.SessionView{}, importsession.ErrUnavailable
		}
	})

	return get, nil
}
