package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/ianazone"
)

func (s *Store) LoadParentByBookID(ctx context.Context, owner ident.OwnerID, id ident.BookID) (domain.BookParent, error) {
	if err := s.check(ctx); err != nil {
		return domain.BookParent{}, err
	}

	if owner <= 0 || id <= 0 {
		return domain.BookParent{}, command.ErrIntegrity
	}

	// Owner-filtered discovery is advisory; lock Account then Book and recheck the chain.
	var accountID int64
	err := s.scope.Scan(ctx, s.pool, `SELECT account_id FROM trading_books WHERE id=$1 AND owner_member_id=$2`,
		[]any{int64(id), int64(owner)}, &accountID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.BookParent{}, safe(err)
	}

	locks := bookscope.New(s.pool, s.scope)
	if err := locks.CheckBookTombstone(ctx, owner, id); err != nil {
		return domain.BookParent{}, parentLockError(err)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookParent{}, command.ErrNotFound
	}

	parent, err := locks.LockAccount(ctx, owner, ident.AccountID(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookParent{}, command.ErrIntegrity
	}
	if err != nil {
		return domain.BookParent{}, parentLockError(err)
	}
	if parent.ID != ident.AccountID(accountID) {
		return domain.BookParent{}, command.ErrIntegrity
	}

	if _, err := account.Restore(parent); err != nil {
		return domain.BookParent{}, command.ErrIntegrity
	}

	if parent.Status != lifecycle.Active {
		return domain.BookParent{}, command.ErrDeleted
	}

	row, err := locks.LockBook(ctx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookParent{}, command.ErrNotFound
	}
	if err != nil {
		return domain.BookParent{}, parentLockError(err)
	}

	if row.ID != id || row.AccountID != parent.ID || row.Owner != owner || row.Venue != parent.Venue {
		return domain.BookParent{}, command.ErrIntegrity
	}

	loaded, err := bookParent(row)
	if err != nil {
		return domain.BookParent{}, err
	}

	if row.Status != lifecycle.Active {
		return domain.BookParent{}, command.ErrDeleted
	}

	return loaded, nil
}

// bookParent keeps only what Import uses after checking the whole stored Book, as Book restoration does.
func bookParent(row bookstate.Snapshot) (domain.BookParent, error) {
	if row.ValidatePersistedMetadata() != nil || !ianazone.Valid(row.ReviewTimezone) {
		return domain.BookParent{}, command.ErrIntegrity
	}

	return domain.BookParent{
		ID:              row.ID,
		Owner:           row.Owner,
		Venue:           row.Venue,
		ProductFamily:   row.ProductFamily,
		PositionMode:    row.PositionMode,
		SettlementAsset: row.SettlementAsset,
		Status:          row.Status,
	}, nil
}

func parentLockError(err error) error {
	if errors.Is(err, bookscope.ErrTombstoned) {
		return command.ErrDeleted
	}
	return safe(err)
}
