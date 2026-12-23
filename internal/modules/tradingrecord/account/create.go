// Package account assembles Account creation. It borrows the pool and Runner of
// its caller. The Account Aggregate stays in the module's internal/domain/account
// because deletion and Import also use it (ADR-0008).
package account

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// CreationOptions requires an owner-bound authority check that returns the approved
// Member policy revision, and an independent durable ID capability.
type CreationOptions struct {
	NextID         func(context.Context) (int64, error)
	Now            func() time.Time
	AuthorizeOwner func(context.Context, string) (int64, error)
}

// NewCreator provides an in-process command; it installs no route or default authority.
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

	withTx := func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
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
			command.ErrConflict,
			command.ErrDeleted,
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

	s, err := application.New(
		withTx,
		func(ctx context.Context) (ident.AccountID, error) {
			id, err := options.NextID(ctx)
			if err != nil {
				return 0, identity.PreparationError(err, command.ErrUnavailable)
			}
			return ident.AccountID(id), nil
		},
		options.Now,
		func(ctx context.Context, owner ident.OwnerID) (int64, error) {
			return options.AuthorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
		},
	)
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}
