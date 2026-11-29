package composition

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	accountstore "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/account"
	queryreader "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	accountapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/account"
	queryapp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAccountCreator connects command dependencies without executing a request.
func NewAccountCreator(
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

	withTx := func(ctx context.Context, fn func(context.Context, persistence.AccountCreationStore) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, accountstore.New(pool, scope))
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

	s, err := accountapp.New(
		withTx,
		func(ctx context.Context) (account.ID, error) {
			id, err := nextID(ctx)
			if err != nil {
				return 0, idPreparationError(err, command.ErrUnavailable)
			}
			return account.ID(id), nil
		},
		now,
		func(ctx context.Context, owner account.OwnerID) (int64, error) {
			return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
		},
	)
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}

// NewAccountLister connects the independent query capability.
func NewAccountLister(
	pool *pgxpool.Pool,
	runner *database.Runner,
	authorizeOwner func(context.Context, string) error,
) (func(context.Context, query.ListAccountsQuery) (query.AccountPage, error), error) {
	if pool == nil || runner == nil || authorizeOwner == nil {
		return nil, query.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, persistence.AccountListReader) error) error {
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, queryreader.New(pool, scope))
		})
		if err != nil {
			return errors.Join(query.ErrUnavailable, err)
		}

		return nil
	}

	s, err := queryapp.NewAccountList(withTx, func(ctx context.Context, owner account.OwnerID) error {
		return authorizeOwner(ctx, strconv.FormatInt(int64(owner), 10))
	})
	if err != nil {
		return nil, err
	}

	return s.Execute, nil
}
