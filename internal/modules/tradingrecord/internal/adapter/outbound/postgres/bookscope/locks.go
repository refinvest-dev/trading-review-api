// Package bookscope shares owner-scoped Account and Book row locks across Record writers.
package bookscope

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var (
	ErrTombstoned            = errors.New("owned scope has a tombstone")
	ErrAccountControlMissing = errors.New("owned Account is missing its control row")
)

// Locks uses an existing READ COMMITTED scope. Callers lock the Account control
// before live Account and Book rows and validate lifecycle for their operation.
type Locks struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) Locks {
	return Locks{pool: pool, scope: scope}
}

// LockAccountControl also works after the Account row is purged.
func (l Locks) LockAccountControl(ctx context.Context, owner ident.OwnerID, id ident.AccountID) error {
	var locked ident.AccountID
	return l.scope.Scan(ctx, l.pool, `SELECT account_id FROM trading_account_controls
WHERE account_id=$1 AND owner_member_id=$2 FOR UPDATE`, []any{int64(id), int64(owner)}, &locked)
}

func (l Locks) LockAccount(ctx context.Context, owner ident.OwnerID, id ident.AccountID) (accountstate.Snapshot, error) {
	err := l.LockAccountControl(ctx, owner, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountstate.Snapshot{}, l.missingAccountControl(ctx, owner, id)
	}
	if err != nil {
		return accountstate.Snapshot{}, err
	}

	row, rowErr := l.LockAccountRow(ctx, owner, id)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return accountstate.Snapshot{}, rowErr
	}
	if err := l.CheckAccountTombstone(ctx, owner, id); err != nil {
		return accountstate.Snapshot{}, err
	}

	return row, rowErr
}

// LockAccountRow requires the caller to have locked the Account control already.
// An execution path must prove any authority to work under a tombstoned Account.
func (l Locks) LockAccountRow(ctx context.Context, owner ident.OwnerID, id ident.AccountID) (accountstate.Snapshot, error) {
	var row accountstate.Snapshot
	rowErr := l.scope.Scan(
		ctx,
		l.pool,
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
	return row, rowErr
}

func (l Locks) CheckAccountTombstone(ctx context.Context, owner ident.OwnerID, id ident.AccountID) error {
	return l.checkTombstone(ctx, owner, int64(id), "TRADING_ACCOUNT")
}

func (l Locks) missingAccountControl(ctx context.Context, owner ident.OwnerID, id ident.AccountID) error {
	if err := l.checkTombstone(ctx, owner, int64(id), "TRADING_ACCOUNT"); err != nil {
		return err
	}

	// Account creation could have committed both rows after the lock lookup.
	// Only an Account still missing its owner-qualified control is inconsistent.
	var missing bool
	err := l.scope.Scan(ctx, l.pool, `SELECT EXISTS(SELECT 1 FROM trading_accounts
WHERE id=$1 AND owner_member_id=$2 AND NOT EXISTS (
    SELECT 1 FROM trading_account_controls WHERE account_id=$1 AND owner_member_id=$2
))`, []any{int64(id), int64(owner)}, &missing)
	if err != nil {
		return err
	}
	if missing {
		return ErrAccountControlMissing
	}

	return pgx.ErrNoRows
}

func (l Locks) LockBook(ctx context.Context, owner ident.OwnerID, id ident.BookID) (bookstate.Snapshot, error) {
	row, rowErr := l.LockBookRow(ctx, owner, id)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return bookstate.Snapshot{}, rowErr
	}

	if err := l.CheckBookTombstone(ctx, owner, id); err != nil {
		return bookstate.Snapshot{}, err
	}

	return row, rowErr
}

// LockBookRow permits deletion execution to lock an already tombstoned Book.
// Its caller must verify the current tombstone belongs to the original request.
func (l Locks) LockBookRow(ctx context.Context, owner ident.OwnerID, id ident.BookID) (bookstate.Snapshot, error) {
	var row bookstate.Snapshot
	err := l.scope.Scan(ctx, l.pool, `SELECT `+Columns+` FROM trading_books
WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`, []any{int64(id), int64(owner)}, Destinations(&row)...)
	return row, err
}

func (l Locks) CheckBookTombstone(ctx context.Context, owner ident.OwnerID, id ident.BookID) error {
	return l.checkTombstone(ctx, owner, int64(id), "TRADING_BOOK")
}

func (l Locks) checkTombstone(ctx context.Context, owner ident.OwnerID, id int64, kind string) error {
	// Use a separate statement after the row-lock wait to see a concurrent commit,
	// including a retained tombstone whose root row is gone.
	var deleted bool
	err := l.scope.Scan(ctx, l.pool, `SELECT EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$1 AND target_type=$2 AND target_id=$3)`, []any{int64(owner), kind, id}, &deleted)
	if err != nil {
		return err
	}

	if deleted {
		return ErrTombstoned
	}
	return nil
}
