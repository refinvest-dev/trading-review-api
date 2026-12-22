package ownerread

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/postgres"
	accountapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/account"
	bookapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAccountLister connects the independent query capability.
func NewAccountLister(
	pool *pgxpool.Pool,
	runner *database.Runner,
	authorizeOwner func(context.Context, string) error,
) (func(context.Context, query.ListAccountsQuery) (query.AccountPage, error), error) {
	if pool == nil || runner == nil || authorizeOwner == nil {
		return nil, query.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.AccountListReader) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, postgres.New(pool, scope))
		})
		if err != nil {
			return errors.Join(query.ErrUnavailable, err)
		}

		return nil
	}

	s, err := accountapp.NewLister(withTx, func(ctx context.Context, owner account.OwnerID) error {
		return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
	})
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}

// NewBookLister connects the independent query capability.
func NewBookLister(
	pool *pgxpool.Pool,
	runner *database.Runner,
	authorizeOwner func(context.Context, string) error,
) (func(context.Context, query.ListBooksQuery) (query.BookPage, error), error) {
	if pool == nil || runner == nil || authorizeOwner == nil {
		return nil, query.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.BookListReader) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, postgres.New(pool, scope))
		})
		if err != nil {
			return errors.Join(query.ErrUnavailable, err)
		}

		return nil
	}

	s, err := bookapp.NewLister(withTx, func(ctx context.Context, owner account.OwnerID) error {
		return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
	})
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}
