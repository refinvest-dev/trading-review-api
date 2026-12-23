package accountdeletion

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func Bind(pool *pgxpool.Pool, scope *database.Scope) accountdelete.Admission {
	s := Store{pool: pool, scope: scope}
	return accountdelete.Admission{Replay: s.replay, LockTarget: s.lockTarget, StoreNew: s.storeNew}
}

func (s Store) requireReadCommitted(ctx context.Context) error {
	var readCommitted bool
	err := s.scope.Scan(ctx, s.pool, "SELECT current_setting('transaction_isolation')='read committed'", nil, &readCommitted)
	if err != nil {
		return unavailable(err)
	}
	if !readCommitted {
		return accountdelete.ErrUnavailable
	}
	return nil
}

func (s Store) lockTarget(ctx context.Context, cmd accountdelete.Command) (accountdelete.Target, error) {
	locks := bookscope.New(s.pool, s.scope)
	row, err := locks.LockAccount(ctx, ident.OwnerID(cmd.OwnerID), ident.AccountID(cmd.AccountID))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return accountdelete.Target{}, accountdelete.ErrNotFound
	case errors.Is(err, bookscope.ErrTombstoned):
		return accountdelete.Target{}, accountdelete.ErrDeleted
	case err != nil:
		return accountdelete.Target{}, unavailable(err)
	}

	if _, err := account.Restore(row); err != nil {
		return accountdelete.Target{}, accountdelete.ErrIntegrity
	}
	if row.Status != lifecycle.Active && row.Status != lifecycle.Archived {
		return accountdelete.Target{}, accountdelete.ErrDeleted
	}
	if row.DeletionGeneration == math.MaxInt64 || row.Version == math.MaxInt64 {
		return accountdelete.Target{}, accountdelete.ErrIntegrity
	}

	return accountdelete.Target{ID: int64(row.ID), Generation: row.DeletionGeneration, Version: row.Version}, nil
}

func unavailable(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return accountdelete.ErrUnavailable
	}
}
