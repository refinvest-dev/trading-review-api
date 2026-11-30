package composition

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	bookstore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/book"
	queryreader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	bookapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/book"
	queryapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewBookCreator connects command dependencies without executing a request.
func NewBookCreator(
	pool *pgxpool.Pool,
	runner *database.Runner,
	nextID func(context.Context) (int64, error),
	now func() time.Time,
	authorizeOwner func(context.Context, string) (int64, error),
) (func(context.Context, command.Command) (command.Result, error), error) {
	if pool == nil ||
		runner == nil ||
		nextID == nil ||
		now == nil ||
		authorizeOwner == nil {
		return nil, command.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, persistence.BookCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, bookstore.New(pool, scope))
		})
		if errors.Is(err, database.ErrCommitUnknown) {
			return errors.Join(command.ErrOutcomeUnknown, err)
		}

		if err == nil {
			return nil
		}

		for _, expected := range []error{
			command.ErrInvalidArgument,
			command.ErrInvalidTimezone,
			command.ErrNotFound,
			command.ErrDeleted,
			command.ErrConflict,
			command.ErrIntegrity,
			command.ErrUnavailable,
			command.ErrAuthorityDenied,
			command.ErrAuthorityUnavailable,
			context.Canceled,
			context.DeadlineExceeded,
		} {
			if errors.Is(err, expected) {
				return err
			}
		}

		return errors.Join(command.ErrUnavailable, err)
	}

	bookService, err := bookapp.New(
		withTx,
		func(ctx context.Context) (book.ID, error) {
			id, err := nextID(ctx)
			if err != nil {
				return 0, idPreparationError(err, command.ErrUnavailable)
			}
			return book.ID(id), nil
		},
		now,
		func(ctx context.Context, owner account.OwnerID) (int64, error) {
			return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
		},
	)
	if err != nil {
		return nil, err
	}

	return bookService.Execute, nil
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

	withTx := func(ctx context.Context, fn func(context.Context, persistence.BookListReader) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, queryreader.New(pool, scope))
		})
		if err != nil {
			return errors.Join(query.ErrUnavailable, err)
		}

		return nil
	}

	s, err := queryapp.NewBookList(withTx, func(ctx context.Context, owner account.OwnerID) error {
		return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
	})
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}
