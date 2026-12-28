// Package postgres reads published LedgerRevisions with their owner, parents and Session deletion.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The ImportSession reads bound the same report by the same size.
const maxQualityBytes = 1 << 20

var _ port.Reader = (*Reader)(nil)

type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

func (r *Reader) GetByID(ctx context.Context, owner ident.OwnerID, revisionID string) (port.Stored, error) {
	var state string
	var facts []byte
	var quality *string
	if err := r.scope.Scan(ctx, r.pool, getSQL, []any{int64(owner), revisionID, maxQualityBytes},
		&state, &facts, &quality); err != nil {
		return port.Stored{}, err
	}
	if err := stateError(state); err != nil {
		return port.Stored{}, err
	}

	return decode(facts, quality)
}

func (r *Reader) ListByBookID(ctx context.Context, owner ident.OwnerID, book ident.BookID, offset int64, size int32) (
	[]port.Stored, int64, error,
) {
	items := make([]port.Stored, 0, size)
	var total int64
	args := []any{int64(owner), int64(book), maxQualityBytes, offset, size}
	err := r.scope.ReadRows(ctx, r.pool, listSQL, args, func(rows pgx.Rows) error {
		seen := false
		for rows.Next() {
			var state string
			var facts []byte
			var quality *string
			if err := rows.Scan(&state, &total, &facts, &quality); err != nil {
				return err
			}
			if err := stateError(state); err != nil {
				return err
			}

			seen = true
			// The guard still gives its one row when the page is empty.
			if facts == nil {
				continue
			}
			stored, err := decode(facts, quality)
			if err != nil {
				return err
			}
			items = append(items, stored)
		}

		if err := rows.Err(); err != nil {
			return err
		}
		if !seen {
			return ledgerrevision.ErrIntegrity
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

func stateError(state string) error {
	switch state {
	case "current":
		return nil
	case "missing":
		return ledgerrevision.ErrNotFound
	case "gone":
		return ledgerrevision.ErrDeleted
	case "unavailable":
		return ledgerrevision.ErrUnavailable
	default:
		return ledgerrevision.ErrIntegrity
	}
}
