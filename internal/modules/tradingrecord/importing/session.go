package importing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/postgres"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewSessionQuery prepares an in-process read for a caller that has checked current Member authority.
func NewSessionQuery(pool *pgxpool.Pool, runner *database.Runner, now func() time.Time) (importsession.Get, error) {
	if pool == nil || runner == nil || now == nil {
		return nil, importsession.ErrUnavailable
	}

	get := app.NewGetSession(func(ctx context.Context, owner account.OwnerID, session domain.ID) (importsession.SessionView, error) {
		var view importsession.SessionView
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var err error
			view, err = store.NewSessionReader(pool, scope).GetByID(ctx, owner, session, now())
			return err
		})
		if err != nil {
			return importsession.SessionView{}, sessionReadError(err)
		}
		return view, nil
	})

	return get, nil
}

// NewSessionList prepares a Book-scoped read for a caller that has checked current Member authority.
func NewSessionList(pool *pgxpool.Pool, runner *database.Runner, now func() time.Time) (importsession.List, error) {
	if pool == nil || runner == nil || now == nil {
		return nil, importsession.ErrUnavailable
	}

	list := app.NewListSessions(func(
		ctx context.Context, owner account.OwnerID, bookID book.ID, offset int64, size int32,
	) ([]importsession.SessionView, int64, error) {
		var items []importsession.SessionView
		var total int64
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var err error
			items, total, err = store.NewSessionReader(pool, scope).ListByBookID(ctx, owner, bookID, offset, size, now())
			return err
		})
		if err != nil {
			return nil, 0, sessionReadError(err)
		}
		return items, total, nil
	})

	return list, nil
}

func sessionReadError(err error) error {
	switch {
	case errors.Is(err, database.ErrRollbackCleanup):
		return importsession.ErrUnavailable
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, importsession.ErrNotFound):
		return importsession.ErrNotFound
	case errors.Is(err, importsession.ErrDeleted):
		return importsession.ErrDeleted
	case errors.Is(err, importsession.ErrIntegrity):
		return importsession.ErrIntegrity
	default:
		return importsession.ErrUnavailable
	}
}
