package bootstrap

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type ownerQueries struct {
	records *tradingrecord.Module
	runner  *database.Runner
}

// NewOwnerQueries composes the in-process query slice. HTTP mounting requires the future verified identity boundary.
func NewOwnerQueries(pool *pgxpool.Pool, runner *database.Runner) (ownerquery.Queries, error) {
	if runner == nil {
		return nil, ownerquery.ErrUnavailable
	}

	records, err := tradingrecord.New(pool)
	if err != nil {
		return nil, err
	}

	return &ownerQueries{records: records, runner: runner}, nil
}

func queryError(err error) error {
	for _, kind := range []error{
		context.Canceled,
		context.DeadlineExceeded,
		ownerquery.ErrInvalidArgument,
		ownerquery.ErrNotFound,
		ownerquery.ErrDeleted,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return ownerquery.ErrUnavailable
}

func (q *ownerQueries) Account(ctx context.Context, request ownerquery.Request) (ownerquery.Account, error) {
	var result ownerquery.Account
	err := q.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		var err error
		result, err = q.records.Bind(scope).Account(ctx, request)
		return err
	})
	if err != nil {
		return ownerquery.Account{}, queryError(err)
	}

	return result, nil
}

func (q *ownerQueries) Book(ctx context.Context, request ownerquery.Request) (ownerquery.Book, error) {
	var result ownerquery.Book
	err := q.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		var err error
		result, err = q.records.Bind(scope).Book(ctx, request)
		return err
	})
	if err != nil {
		return ownerquery.Book{}, queryError(err)
	}

	return result, nil
}
