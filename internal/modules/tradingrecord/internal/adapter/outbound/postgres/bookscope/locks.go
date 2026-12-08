// Package bookscope shares owner-scoped Account and Book row locks across Record writers.
package bookscope

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var ErrTombstoned = errors.New("owned scope has a tombstone")

// Locks uses an existing READ COMMITTED scope. Callers lock Account before Book and
// validate the current relationship and lifecycle for their own operation.
type Locks struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) Locks {
	return Locks{pool: pool, scope: scope}
}

func (l Locks) LockAccount(ctx context.Context, owner account.OwnerID, id account.ID) (account.Snapshot, error) {
	var row account.Snapshot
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
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return account.Snapshot{}, rowErr
	}

	if err := l.checkTombstone(ctx, owner, int64(id), "TRADING_ACCOUNT"); err != nil {
		return account.Snapshot{}, err
	}

	return row, rowErr
}

func (l Locks) LockBook(ctx context.Context, owner account.OwnerID, id book.ID) (book.Snapshot, error) {
	row, rowErr := l.LockBookRow(ctx, owner, id)
	if rowErr != nil && !errors.Is(rowErr, pgx.ErrNoRows) {
		return book.Snapshot{}, rowErr
	}

	if err := l.CheckBookTombstone(ctx, owner, id); err != nil {
		return book.Snapshot{}, err
	}

	return row, rowErr
}

// LockBookRow permits deletion execution to lock an already tombstoned Book.
// Its caller must verify the current tombstone belongs to the original request.
func (l Locks) LockBookRow(ctx context.Context, owner account.OwnerID, id book.ID) (book.Snapshot, error) {
	var row book.Snapshot
	err := l.scope.Scan(ctx, l.pool, `SELECT `+Columns+` FROM trading_books
WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`, []any{int64(id), int64(owner)}, Destinations(&row)...)
	return row, err
}

func (l Locks) CheckBookTombstone(ctx context.Context, owner account.OwnerID, id book.ID) error {
	return l.checkTombstone(ctx, owner, int64(id), "TRADING_BOOK")
}

func (l Locks) checkTombstone(ctx context.Context, owner account.OwnerID, id int64, kind string) error {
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
