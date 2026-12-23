package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func (s *Store) LoadParentByBookID(ctx context.Context, owner ident.OwnerID, id ident.BookID) (*book.Book, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	if owner <= 0 || id <= 0 {
		return nil, command.ErrIntegrity
	}

	// Owner-filtered discovery is advisory; lock Account then Book and recheck the chain.
	var accountID int64
	err := s.scope.Scan(ctx, s.pool, `SELECT account_id FROM trading_books WHERE id=$1 AND owner_member_id=$2`,
		[]any{int64(id), int64(owner)}, &accountID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, safe(err)
	}

	locks := bookscope.New(s.pool, s.scope)
	if err := locks.CheckBookTombstone(ctx, owner, id); err != nil {
		return nil, parentLockError(err)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.ErrNotFound
	}

	parent, err := locks.LockAccount(ctx, owner, ident.AccountID(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.ErrIntegrity
	}
	if err != nil {
		return nil, parentLockError(err)
	}
	if parent.ID != ident.AccountID(accountID) {
		return nil, command.ErrIntegrity
	}

	if _, err := account.Restore(parent); err != nil {
		return nil, command.ErrIntegrity
	}

	if parent.Status != lifecycle.Active {
		return nil, command.ErrDeleted
	}

	row, err := locks.LockBook(ctx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.ErrNotFound
	}
	if err != nil {
		return nil, parentLockError(err)
	}

	if row.ID != id || row.AccountID != parent.ID || row.Owner != owner || row.Venue != parent.Venue {
		return nil, command.ErrIntegrity
	}

	model, err := book.Restore(row)
	if err != nil {
		return nil, command.ErrIntegrity
	}

	if row.Status != lifecycle.Active {
		return nil, command.ErrDeleted
	}

	return model, nil
}

func parentLockError(err error) error {
	if errors.Is(err, bookscope.ErrTombstoned) {
		return command.ErrDeleted
	}
	return safe(err)
}
