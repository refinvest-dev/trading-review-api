package tradingrecord

import (
	"context"
	"errors"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/book"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type BookCreationOptions struct {
	NextID         func(context.Context) (int64, error)
	Now            func() time.Time
	AuthorizeOwner func(context.Context, string) error
}

// NewBookCreator composes an in-process command. It installs no schemas/routes or default authority.
func (m *Module) NewBookCreator(runner *database.Runner, options BookCreationOptions) (func(context.Context, command.Command) (command.Result, error), error) {
	if m == nil ||
		m.pool == nil ||
		runner == nil ||
		options.NextID == nil ||
		options.Now == nil ||
		options.AuthorizeOwner == nil {
		return nil, command.ErrUnavailable
	}

	tx := func(ctx context.Context, fn func(context.Context, persistence.BookCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error { return fn(ctx, store.New(m.pool, scope)) })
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
			context.Canceled,
			context.DeadlineExceeded,
		} {
			if errors.Is(err, expected) {
				return err
			}
		}

		return errors.Join(command.ErrUnavailable, err)
	}
	bookService, err := service.New(
		tx,
		func(ctx context.Context) (book.ID, error) {
			id, err := options.NextID(ctx)
			return book.ID(id), err
		},
		options.Now,
		func(ctx context.Context, owner account.OwnerID) error {
			return options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
		},
	)
	if err != nil {
		return nil, err
	}

	return bookService.Execute, nil
}
