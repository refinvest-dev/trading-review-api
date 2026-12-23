// Package postgres reads the current access to the parents of Analysis Runs.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ contract.Access = (*Store)(nil)

type Store struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Store { return &Store{pool: pool, scope: scope} }

// The states follow the Guard of the ImportSession list (ADR-093): a tombstone outlives its root row.
const bookStateSQL = `
SELECT CASE
    WHEN EXISTS (SELECT 1 FROM trading_deleted_resources d
                 WHERE d.owner_member_id=$1 AND d.target_type='TRADING_BOOK' AND d.target_id=$2)
        THEN 'gone'
    WHEN b.id IS NULL THEN 'missing'
    WHEN b.status<>'ACTIVE' OR a.status<>'ACTIVE' OR EXISTS (SELECT 1 FROM trading_deleted_resources d
                 WHERE d.owner_member_id=$1 AND d.target_type='TRADING_ACCOUNT' AND d.target_id=b.account_id)
        THEN 'gone'
    WHEN a.id IS NULL OR a.venue<>b.venue THEN 'corrupt'
    ELSE 'current' END
FROM (SELECT 1) seed
LEFT JOIN trading_books b ON (b.id,b.owner_member_id)=($2,$1)
LEFT JOIN trading_accounts a ON (a.id,a.owner_member_id)=(b.account_id,b.owner_member_id)`

func (s *Store) CheckBook(ctx context.Context, ownerID, bookID int64) error {
	if ownerID <= 0 || bookID <= 0 {
		return contract.ErrNotFound
	}

	var state string
	if err := s.scope.Scan(ctx, s.pool, bookStateSQL, []any{ownerID, bookID}, &state); err != nil {
		return err
	}

	switch state {
	case "current":
		return nil
	case "missing":
		return contract.ErrNotFound
	case "gone":
		return contract.ErrDeleted
	default:
		return contract.ErrIntegrity
	}
}

// A published Revision keeps its ACCEPTED Session until a deletion removes it.
const sessionStateSQL = `
SELECT requested.id, s.status, s.deletion_pending, EXISTS (SELECT 1 FROM trading_deleted_resources d
    WHERE d.owner_member_id=$1 AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=requested.id)
FROM unnest($3::bigint[]) AS requested(id)
LEFT JOIN trading_import_sessions s ON s.id=requested.id AND s.owner_member_id=$1 AND s.trading_book_id=$2`

func (s *Store) BlockedSessions(ctx context.Context, ownerID, bookID int64, sessionIDs []int64) ([]int64, error) {
	var blocked []int64
	err := s.scope.ReadRows(ctx, s.pool, sessionStateSQL, []any{ownerID, bookID, sessionIDs}, func(rows pgx.Rows) error {
		for rows.Next() {
			var id int64
			var status pgtype.Text
			var pending pgtype.Bool
			var deleted bool
			if err := rows.Scan(&id, &status, &pending, &deleted); err != nil {
				return err
			}

			switch {
			case deleted || pending.Bool:
				blocked = append(blocked, id)
			case status.String != "ACCEPTED":
				return contract.ErrIntegrity
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return blocked, nil
}
