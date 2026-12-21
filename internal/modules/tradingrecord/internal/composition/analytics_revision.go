package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/analyticsrevision"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewAnalyticsRevisionReader(pool *pgxpool.Pool, runner *database.Runner) (query.Reader, error) {
	if pool == nil || runner == nil {
		return nil, query.ErrUnavailable
	}

	return app.NewReader(func(
		ctx context.Context, read func(context.Context, persistence.AnalyticsRevisionReader) error,
	) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return read(ctx, store.New(pool, scope))
		})
		if err != nil {
			return analyticsRevisionError(err)
		}
		return nil
	}), nil
}

func analyticsRevisionError(err error) error {
	switch {
	case errors.Is(err, database.ErrRollbackCleanup):
		return query.ErrUnavailable
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, query.ErrNotFound):
		return query.ErrNotFound
	case errors.Is(err, query.ErrIntegrity):
		return query.ErrIntegrity
	default:
		return query.ErrUnavailable
	}
}
