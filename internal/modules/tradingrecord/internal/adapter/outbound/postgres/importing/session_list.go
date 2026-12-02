package importing

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	pins "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
)

// Count and page use the same visibility predicate. Inlining lets the page use
// the Book's order index independently of the count. Only page rows are projected.
const listSessionsSQL = `
WITH guard AS (
    SELECT CASE
        WHEN current_setting('transaction_isolation') <> 'read committed' THEN 'unavailable'
        WHEN EXISTS (SELECT 1 FROM trading_deleted_resources d
                     WHERE d.owner_member_id=$1 AND d.target_type='TRADING_BOOK' AND d.target_id=$2)
            THEN 'gone'
        WHEN b.id IS NULL THEN 'missing'
        WHEN b.status<>'ACTIVE' OR a.status<>'ACTIVE' OR EXISTS (SELECT 1 FROM trading_deleted_resources d
                     WHERE d.owner_member_id=$1 AND d.target_type='TRADING_ACCOUNT' AND d.target_id=b.account_id)
            THEN 'gone'
        WHEN a.id IS NULL OR a.venue<>b.venue THEN 'corrupt'
        ELSE 'current' END AS state
    FROM (SELECT 1) seed
    LEFT JOIN trading_books b ON (b.id,b.owner_member_id)=($2,$1)
    LEFT JOIN trading_accounts a ON (a.id,a.owner_member_id)=(b.account_id,b.owner_member_id)
), visible AS NOT MATERIALIZED (
    SELECT s.id, s.created_at
    FROM trading_import_sessions s CROSS JOIN guard g
    WHERE g.state='current' AND (s.trading_book_id,s.owner_member_id)=($2,$1)
        AND NOT s.deletion_pending
        AND NOT EXISTS (SELECT 1 FROM trading_deleted_resources d
                        WHERE d.owner_member_id=$1 AND d.target_type='TRADING_IMPORT_SESSION' AND d.target_id=s.id)
), total AS (
    SELECT count(*) AS n FROM visible
), page AS (
    SELECT id, created_at FROM visible ORDER BY created_at DESC, id DESC
    LIMIT $7 OFFSET $3
)
SELECT g.state, total.n, CASE WHEN p.id IS NOT NULL THEN ` + sessionProjectionSQL + ` END
FROM guard g CROSS JOIN total LEFT JOIN page p ON true
LEFT JOIN trading_import_sessions s ON s.id=p.id
` + sessionPublicationJoinSQL + `
ORDER BY p.created_at DESC, p.id DESC`

func (r *SessionReader) ListByBookID(
	ctx context.Context, owner account.OwnerID, bookID book.ID, offset int64, size int32, now time.Time,
) ([]importsession.SessionView, int64, error) {
	if r == nil || owner <= 0 || bookID <= 0 || offset < 0 || size < 1 ||
		size > importsession.MaxPageSize || now.IsZero() {
		return nil, 0, importsession.ErrIntegrity
	}

	items := make([]importsession.SessionView, 0, size)
	expectedBook := strconv.FormatInt(int64(bookID), 10)
	var total int64
	args := []any{int64(owner), int64(bookID), offset, now.UTC(), pins.MaxPinBytes, maxQualityBytes, size}
	err := r.scope.ReadRows(ctx, r.pool, listSessionsSQL, args, func(rows pgx.Rows) error {
		seen, emptyPage := false, false
		for rows.Next() {
			var state string
			var count int64
			var raw []byte
			if err := rows.Scan(&state, &count, &raw); err != nil {
				return err
			}

			switch state {
			case "missing":
				return importsession.ErrNotFound
			case "gone":
				return importsession.ErrDeleted
			case "unavailable":
				return importsession.ErrUnavailable
			case "current":
			default:
				return importsession.ErrIntegrity
			}

			if emptyPage || (seen && count != total) {
				return importsession.ErrIntegrity
			}

			total = count
			if raw == nil {
				if seen {
					return importsession.ErrIntegrity
				}
				emptyPage = true
			} else {
				view, err := decodeSessionProjection(raw)
				if err != nil {
					return err
				}

				id, err := strconv.ParseInt(view.ID, 10, 64)
				if err != nil || id <= 0 || view.TradingBookID != expectedBook || len(items) >= int(size) {
					return importsession.ErrIntegrity
				}
				items = append(items, view)
			}

			seen = true
		}

		if err := rows.Err(); err != nil {
			return err
		}
		if !seen {
			return importsession.ErrIntegrity
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	return items, total, nil
}
