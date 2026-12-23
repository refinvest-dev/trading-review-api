// Package postgres implements Tx-bound Account creation against existing TR relation names.
// It uses the Auth-owned lock capability and installs no schemas.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const operation = "createTradingAccount"

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) check(ctx context.Context) error {
	if s == nil {
		return database.ErrNoTx
	}

	var readCommitted bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT current_setting('transaction_isolation')='read committed'`, nil, &readCommitted); err != nil {
		return err
	}

	if !readCommitted {
		return command.ErrUnavailable
	}

	return nil
}

func (s *Store) Lookup(ctx context.Context, owner ident.OwnerID, key string) (port.AccountCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return port.AccountCreationClaim{}, err
	}

	var id *int64
	var fp string
	err := s.scope.Scan(
		ctx,
		s.pool,
		`SELECT payload_fingerprint,resource_id FROM trading_idempotency
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 FOR UPDATE`,
		[]any{int64(owner), operation, key},
		&fp,
		&id,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.AccountCreationClaim{New: true}, nil
	}

	if err != nil {
		return port.AccountCreationClaim{}, err
	}

	if id == nil || *id <= 0 || len(fp) != 64 {
		return port.AccountCreationClaim{}, command.ErrIntegrity
	}

	return port.AccountCreationClaim{AccountID: ident.AccountID(*id), Fingerprint: fp}, nil
}

func (s *Store) Claim(ctx context.Context, owner ident.OwnerID, key, fingerprint string) (port.AccountCreationClaim, error) {
	if err := s.check(ctx); err != nil {
		return port.AccountCreationClaim{}, err
	}

	count, err := s.scope.Exec(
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
		return port.AccountCreationClaim{}, err
	}

	if count == 1 {
		return port.AccountCreationClaim{New: true, Fingerprint: fingerprint}, nil
	}
	// A new READ COMMITTED statement sees the competitor that the unique insert waited for.
	claim, err := s.Lookup(ctx, owner, key)
	if err == nil && claim.New {
		return port.AccountCreationClaim{}, command.ErrIntegrity
	}

	return claim, err
}

func (s *Store) LoadByID(ctx context.Context, owner ident.OwnerID, id ident.AccountID) (*account.Account, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	var row accountstate.Snapshot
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
	// Separate statement after the row lock: a deletion that committed while waiting is visible.
	var deleted bool
	if err := s.scope.Scan(ctx, s.pool, `SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$1 AND target_type='TRADING_ACCOUNT' AND target_id=$2)`, []any{int64(owner), int64(id)}, &deleted); err != nil {
		return nil, err
	}

	if deleted {
		return nil, command.ErrDeleted
	}

	if missing {
		return nil, command.ErrIntegrity
	}

	restored, err := account.Restore(row)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return restored, nil
}

func (s *Store) Insert(ctx context.Context, aggregate *account.Account) (*account.Account, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}

	row, err := aggregate.Snapshot()
	if err != nil ||
		row.Status != lifecycle.Active ||
		row.DeletionGeneration != 0 ||
		row.Version != 0 ||
		!row.CreatedAt.Equal(row.UpdatedAt) {
		return nil, command.ErrIntegrity
	}

	var saved accountstate.Snapshot
	err = s.scope.Scan(
		ctx,
		s.pool,
		`INSERT INTO trading_accounts
(id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at,version)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
RETURNING id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at,version`,
		[]any{
			int64(row.ID),
			int64(row.Owner),
			row.Venue,
			row.DisplayName,
			string(row.Status),
			row.DeletionGeneration,
			row.CreatedAt,
			row.UpdatedAt,
			row.Version,
		},
		&saved.ID,
		&saved.Owner,
		&saved.Venue,
		&saved.DisplayName,
		&saved.Status,
		&saved.DeletionGeneration,
		&saved.CreatedAt,
		&saved.UpdatedAt,
		&saved.Version,
	)
	if err != nil {
		return nil, err
	}

	_, err = s.scope.Exec(ctx, s.pool, `INSERT INTO trading_account_controls (account_id,owner_member_id)
VALUES ($1,$2)`, int64(saved.ID), int64(saved.Owner))
	if err != nil {
		return nil, err
	}

	restored, err := account.Restore(saved)
	if err != nil {
		return nil, errors.Join(command.ErrIntegrity, err)
	}

	return restored, nil
}

func (s *Store) Complete(ctx context.Context, owner ident.OwnerID, key string, id ident.AccountID) error {
	if err := s.check(ctx); err != nil {
		return err
	}

	if id <= 0 {
		return command.ErrIntegrity
	}

	n, err := s.scope.Exec(
		ctx,
		s.pool,
		`UPDATE trading_idempotency SET resource_id=$4
WHERE owner_member_id=$1 AND operation_id=$2 AND request_key=$3 AND resource_id IS NULL`,
		int64(owner),
		operation,
		key,
		int64(id),
	)
	if err != nil {
		return err
	}

	if n != 1 {
		return command.ErrIntegrity
	}

	return nil
}
