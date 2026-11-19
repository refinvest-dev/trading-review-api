package importing

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
)

func (s *Store) LoadParentByBookID(ctx context.Context, owner account.OwnerID, id book.ID) (*book.Book, error) {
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

	if err := s.deleted(ctx, owner, int64(id), "TRADING_BOOK"); err != nil {
		return nil, err
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.ErrNotFound
	}

	var parent account.Snapshot
	err = s.scope.Scan(
		ctx,
		s.pool,
		`SELECT id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at,version
FROM trading_accounts WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{accountID, int64(owner)},
		&parent.ID,
		&parent.Owner,
		&parent.Venue,
		&parent.DisplayName,
		&parent.Status,
		&parent.DeletionGeneration,
		&parent.CreatedAt,
		&parent.UpdatedAt,
		&parent.Version,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, safe(err)
	}

	if err := s.deleted(ctx, owner, accountID, "TRADING_ACCOUNT"); err != nil {
		return nil, err
	}

	if errors.Is(err, pgx.ErrNoRows) || parent.ID != account.ID(accountID) {
		return nil, command.ErrIntegrity
	}

	if _, err := account.Restore(parent); err != nil {
		return nil, command.ErrIntegrity
	}

	if parent.Status != account.Active {
		return nil, command.ErrDeleted
	}

	var row book.Snapshot
	err = s.scope.Scan(
		ctx,
		s.pool,
		`SELECT id,account_id,owner_member_id,venue,display_name,product_family,position_mode,
settlement_asset,review_timezone,status,deletion_generation,created_at,updated_at,version,latest_ledger_revision_id::text
FROM trading_books WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{int64(id), int64(owner)},
		&row.ID,
		&row.AccountID,
		&row.Owner,
		&row.Venue,
		&row.DisplayName,
		&row.ProductFamily,
		&row.PositionMode,
		&row.SettlementAsset,
		&row.ReviewTimezone,
		&row.Status,
		&row.DeletionGeneration,
		&row.CreatedAt,
		&row.UpdatedAt,
		&row.Version,
		&row.LatestLedgerRevisionID,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, safe(err)
	}

	if err := s.deleted(ctx, owner, int64(id), "TRADING_BOOK"); err != nil {
		return nil, err
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, command.ErrNotFound
	}

	if row.ID != id || row.AccountID != parent.ID || row.Owner != owner || row.Venue != parent.Venue {
		return nil, command.ErrIntegrity
	}

	model, err := book.Restore(row)
	if err != nil {
		return nil, command.ErrIntegrity
	}

	if row.Status != account.Active {
		return nil, command.ErrDeleted
	}

	return model, nil
}
