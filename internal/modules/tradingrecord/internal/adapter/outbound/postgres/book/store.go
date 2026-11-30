// Package book implements transaction-bound Book creation using existing Trading Review relations.
package book

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

const operation = "createTradingBook"

const columns = `id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,
review_timezone,status,deletion_generation,created_at,updated_at,version,latest_ledger_revision_id::text`

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) Lookup(ctx context.Context, owner account.OwnerID, key string) (persistence.BookCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return persistence.BookCreationClaim{}, err
	}

	var id *int64
	var fingerprint string
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT resource_id,payload_fingerprint FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{int64(owner), operation, key},
		&id,
		&fingerprint,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return persistence.BookCreationClaim{New: true}, nil
	}

	if err != nil {
		return persistence.BookCreationClaim{}, err
	}

	claim := persistence.BookCreationClaim{Fingerprint: fingerprint}
	if id != nil {
		claim.BookID = book.ID(*id)
	}
	// NULL/0 is an invalid existing mapping, never New. Application checks it after current parent Guard.
	return claim, nil
}

func (s *Store) Claim(ctx context.Context, owner account.OwnerID, key, fingerprint string) (persistence.BookCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return persistence.BookCreationClaim{}, err
	}

	n, err := s.scope.Exec(
		ctx,
		s.pool,
		`INSERT INTO trading_idempotency(owner_member_id,operation_id,request_key,payload_fingerprint)
VALUES($1,$2,$3,$4) ON CONFLICT(owner_member_id,operation_id,request_key) DO NOTHING`,
		int64(owner),
		operation,
		key,
		fingerprint,
	)
	if err != nil {
		return persistence.BookCreationClaim{}, err
	}

	if n == 1 {
		return persistence.BookCreationClaim{New: true, Fingerprint: fingerprint}, nil
	}

	claim, err := s.Lookup(ctx, owner, key) // Separate READ COMMITTED statement after the unique-key wait.
	if err == nil && claim.New {
		return persistence.BookCreationClaim{}, command.ErrIntegrity
	}

	return claim, err
}

func (s *Store) LoadParentByID(ctx context.Context, owner account.OwnerID, id account.ID) (*account.Account, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	var row account.Snapshot
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at,version
FROM trading_accounts WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{int64(id), int64(owner)},
		&row.ID,
		&row.Owner,
		&row.Venue,
		&row.DisplayName,
		&row.Status,
		&row.DeletionGeneration,
		&row.CreatedAt,
		&row.UpdatedAt,
		&row.Version,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	missing := errors.Is(err, pgx.ErrNoRows)
	if err := s.checkTombstone(ctx, owner, int64(id), "TRADING_ACCOUNT"); err != nil {
		return nil, err
	}

	if missing {
		return nil, command.ErrNotFound
	}

	parent, err := account.Restore(row)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return parent, nil
}

func (s *Store) LoadReplayByID(ctx context.Context, owner account.OwnerID, id book.ID) (book.Snapshot, error) {
	if err := s.check(ctx); err != nil {
		return book.Snapshot{}, err
	}

	var row book.Snapshot
	err := s.scope.Scan(ctx, s.pool, `SELECT `+columns+` FROM trading_books WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
		[]any{int64(id), int64(owner)}, destinations(&row)...)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return book.Snapshot{}, err
	}

	missing := errors.Is(err, pgx.ErrNoRows)
	if err := s.checkTombstone(ctx, owner, int64(id), "TRADING_BOOK"); err != nil {
		return book.Snapshot{}, err
	}

	if missing {
		return book.Snapshot{}, command.ErrIntegrity
	}

	// This locked projection is only consumed by same-key replay.
	return row, nil
}

func (s *Store) Insert(ctx context.Context, aggregate *book.Book) (*book.Book, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	row, err := aggregate.Snapshot()
	if err != nil ||
		row.Status != account.Active ||
		row.DeletionGeneration != 0 ||
		row.Version != 0 ||
		row.LatestLedgerRevisionID != nil ||
		!row.CreatedAt.Equal(row.UpdatedAt) {
		return nil, command.ErrIntegrity
	}
	// Reentrant parent locking also protects direct capability use; no cached authorization snapshot.
	parent, err := s.LoadParentByID(ctx, row.Owner, row.AccountID)
	if err != nil {
		return nil, err
	}

	parentState, err := parent.Snapshot()
	if err != nil || parentState.Venue != row.Venue {
		return nil, command.ErrIntegrity
	}
	if parentState.Status != account.Active {
		return nil, command.ErrDeleted
	}

	var saved book.Snapshot
	err = s.scope.Scan(
		ctx,
		s.pool,
		`INSERT INTO trading_books
(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,
deletion_generation,created_at,updated_at,version,latest_ledger_revision_id)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULL) RETURNING `+columns,
		[]any{
			int64(row.ID),
			int64(row.AccountID),
			int64(row.Owner),
			row.Venue,
			row.DisplayName,
			row.ProductFamily,
			row.PositionMode,
			row.SettlementAsset,
			row.ReviewTimezone,
			string(row.Status),
			row.DeletionGeneration,
			row.CreatedAt,
			row.UpdatedAt,
			row.Version,
		},
		destinations(&saved)...,
	)
	if err != nil {
		return nil, err
	}

	restored, err := book.Restore(saved)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return restored, nil
}

func (s *Store) Complete(ctx context.Context, owner account.OwnerID, key string, id book.ID) error {
	if err := s.check(ctx); err != nil {
		return err
	}

	if id <= 0 {
		return command.ErrIntegrity
	}

	n, err := s.scope.Exec(ctx, s.pool, `UPDATE trading_idempotency SET resource_id=$4
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 AND resource_id IS NULL
AND EXISTS(SELECT 1 FROM trading_books WHERE id=$4 AND owner_member_id=$1)`, int64(owner), operation, key, int64(id))
	if err != nil {
		return err
	}

	if n != 1 {
		return command.ErrIntegrity
	}

	return nil
}

func (s *Store) check(ctx context.Context) error {
	if s == nil {
		return database.ErrNoTx
	}

	var valid bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT current_setting('transaction_isolation')='read committed'`, nil, &valid); err != nil {
		return err
	}

	if !valid {
		return command.ErrUnavailable
	}

	return nil
}

func (s *Store) checkTombstone(ctx context.Context, owner account.OwnerID, id int64, kind string) error {
	var deleted bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$1 AND target_type=$2 AND target_id=$3)`, []any{int64(owner), kind, id}, &deleted); err != nil {
		return err
	}

	if deleted {
		return command.ErrDeleted
	}

	return nil
}

func destinations(row *book.Snapshot) []any {
	return []any{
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
	}
}
