// Package postgres implements transaction-bound Book creation using existing Trading Review relations.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

const operation = "createTradingBook"

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) Lookup(ctx context.Context, owner ident.OwnerID, key string) (port.BookCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return port.BookCreationClaim{}, err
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
		return port.BookCreationClaim{New: true}, nil
	}

	if err != nil {
		return port.BookCreationClaim{}, err
	}

	claim := port.BookCreationClaim{Fingerprint: fingerprint}
	if id != nil {
		claim.BookID = ident.BookID(*id)
	}
	// NULL/0 is an invalid existing mapping, never New. Application checks it after current parent Guard.
	return claim, nil
}

func (s *Store) Claim(ctx context.Context, owner ident.OwnerID, key, fingerprint string) (port.BookCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return port.BookCreationClaim{}, err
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
		return port.BookCreationClaim{}, err
	}

	if n == 1 {
		return port.BookCreationClaim{New: true, Fingerprint: fingerprint}, nil
	}

	claim, err := s.Lookup(ctx, owner, key) // Separate READ COMMITTED statement after the unique-key wait.
	if err == nil && claim.New {
		return port.BookCreationClaim{}, command.ErrIntegrity
	}

	return claim, err
}

func (s *Store) LoadParentByID(ctx context.Context, owner ident.OwnerID, id ident.AccountID) (domain.AccountParent, error) {
	if err := s.check(ctx); err != nil {
		return domain.AccountParent{}, err
	}

	locks := bookscope.New(s.pool, s.scope)
	row, err := locks.LockAccount(ctx, owner, id)
	switch {
	case errors.Is(err, bookscope.ErrTombstoned):
		return domain.AccountParent{}, command.ErrDeleted
	case errors.Is(err, pgx.ErrNoRows):
		return domain.AccountParent{}, command.ErrNotFound
	case err != nil:
		return domain.AccountParent{}, err
	}

	return accountParent(row)
}

// accountParent keeps only what Book creation uses after checking the whole stored Account.
func accountParent(row accountstate.Snapshot) (domain.AccountParent, error) {
	if err := row.ValidatePersistedMetadata(); err != nil {
		return domain.AccountParent{}, errors.Join(command.ErrIntegrity, err)
	}

	return domain.AccountParent{ID: row.ID, Owner: row.Owner, Venue: row.Venue, Status: row.Status}, nil
}

func (s *Store) LoadReplayByID(ctx context.Context, owner ident.OwnerID, id ident.BookID) (bookstate.Snapshot, error) {
	if err := s.check(ctx); err != nil {
		return bookstate.Snapshot{}, err
	}

	locks := bookscope.New(s.pool, s.scope)
	row, err := locks.LockBook(ctx, owner, id)
	switch {
	case errors.Is(err, bookscope.ErrTombstoned):
		return bookstate.Snapshot{}, command.ErrDeleted
	case errors.Is(err, pgx.ErrNoRows):
		return bookstate.Snapshot{}, command.ErrIntegrity
	case err != nil:
		return bookstate.Snapshot{}, err
	}

	// This locked projection is only consumed by same-key replay.
	return row, nil
}

func (s *Store) Insert(ctx context.Context, aggregate *domain.Book) (*domain.Book, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	row, err := aggregate.Snapshot()
	if err != nil ||
		row.Status != lifecycle.Active ||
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

	if parent.Venue != row.Venue {
		return nil, command.ErrIntegrity
	}
	if parent.Status != lifecycle.Active {
		return nil, command.ErrDeleted
	}

	var saved bookstate.Snapshot
	err = s.scope.Scan(
		ctx,
		s.pool,
		`INSERT INTO trading_books
(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,
deletion_generation,created_at,updated_at,version,latest_ledger_revision_id)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULL) RETURNING `+bookscope.Columns,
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
		bookscope.Destinations(&saved)...,
	)
	if err != nil {
		return nil, err
	}

	restored, err := domain.Restore(saved)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return restored, nil
}

func (s *Store) Complete(ctx context.Context, owner ident.OwnerID, key string, id ident.BookID) error {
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
