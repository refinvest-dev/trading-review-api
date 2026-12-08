package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// NewBookDeletionWorker prepares in-process execution using a borrowed pool and Runner.
func NewBookDeletionWorker(pool *pgxpool.Pool, runner *database.Runner) (*deletion.BookWorker, error) {
	if pool == nil || runner == nil {
		return nil, bookdelete.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}

	return deletion.NewBookWorker(func(ctx context.Context, execute func(context.Context, bookdelete.Execution) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return execute(ctx, records.BindBookDeletionExecution(scope))
		})
		switch {
		case err == nil:
			return nil
		case errors.Is(err, database.ErrCommitUnknown):
			return bookdelete.ErrLeaseOutcomeUnknown
		case errors.Is(err, bookdelete.ErrLeaseLost):
			return bookdelete.ErrLeaseLost
		case errors.Is(err, bookdelete.ErrExecutionControl):
			return bookdelete.ErrExecutionControl
		case errors.Is(err, bookdelete.ErrExecutionDeadline):
			return bookdelete.ErrExecutionDeadline
		default:
			return bookDeletionError(err)
		}
	}), nil
}
