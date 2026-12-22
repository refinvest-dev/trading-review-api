// Package book assembles Book creation. It borrows the pool and Runner of its
// caller. The Book Aggregate stays in the module's internal/domain/book because
// deletion, Import and the owner reads also use it (ADR-0008).
package book

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// CreationOptions requires current owner authority and an independent durable ID capability.
type CreationOptions struct {
	NextID func(context.Context) (int64, error)
	Now    func() time.Time
	// AuthorizeOwner returns the verified Member policy revision.
	AuthorizeOwner func(context.Context, string) (int64, error)
}

// NewCreator provides an in-process command; it installs no schema or route.
func NewCreator(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options CreationOptions,
) (func(context.Context, command.Command) (command.Result, error), error) {
	if pool == nil ||
		runner == nil ||
		options.NextID == nil ||
		options.Now == nil ||
		options.AuthorizeOwner == nil {
		return nil, command.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.BookCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, postgres.New(pool, scope))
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

	bookService, err := application.New(
		withTx,
		func(ctx context.Context) (domain.ID, error) {
			id, err := options.NextID(ctx)
			if err != nil {
				return 0, identity.PreparationError(err, command.ErrUnavailable)
			}
			return domain.ID(id), nil
		},
		options.Now,
		func(ctx context.Context, owner account.OwnerID) (int64, error) {
			return options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
		},
	)
	if err != nil {
		return nil, err
	}

	return bookService.Execute, nil
}
