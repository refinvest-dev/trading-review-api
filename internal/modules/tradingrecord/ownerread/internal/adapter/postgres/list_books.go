package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

var _ port.BookListReader = (*Reader)(nil)

const listBooksSQL = `
WITH parent AS (
    SELECT id, owner_member_id, venue, status, deletion_generation
    FROM trading_accounts
    WHERE owner_member_id = $1 AND id = $2
), guard AS (
    SELECT row_to_json(a) AS parent_data,
        EXISTS (
            SELECT 1 FROM trading_deleted_resources d
            WHERE d.owner_member_id = $1
                AND d.target_type = 'TRADING_ACCOUNT' AND d.target_id = $2
        ) AS parent_deleted
    FROM (SELECT 1) seed LEFT JOIN parent a ON true
), visible AS (
    SELECT b.id, b.account_id, b.owner_member_id, b.venue, b.display_name,
        b.product_family, b.position_mode, b.settlement_asset, b.review_timezone,
        b.status, b.deletion_generation, b.created_at
    FROM trading_books b
    JOIN parent a ON b.account_id = a.id AND b.owner_member_id = a.owner_member_id
    CROSS JOIN guard g
    WHERE a.status IN ('ACTIVE', 'ARCHIVED') AND NOT g.parent_deleted
        AND b.status IN ('ACTIVE', 'ARCHIVED')
        AND NOT EXISTS (
            SELECT 1 FROM trading_deleted_resources d
            WHERE d.owner_member_id = $1
                AND d.target_type = 'TRADING_BOOK' AND d.target_id = b.id
        )
), total AS (
    SELECT count(*) AS n FROM visible
), page_items AS (
    SELECT * FROM visible
    ORDER BY created_at DESC, id DESC
    LIMIT $4 OFFSET $3
)
SELECT current_setting('transaction_isolation') = 'read committed',
    g.parent_data, g.parent_deleted, total.n, row_to_json(p)
FROM guard g CROSS JOIN total LEFT JOIN page_items p ON true
ORDER BY p.created_at DESC, p.id DESC`

func (r *Reader) ListBooks(
	ctx context.Context,
	owner ident.OwnerID,
	parentID ident.AccountID,
	offset int64,
	size int32,
) (port.BookListSnapshot, error) {
	if r == nil {
		return port.BookListSnapshot{}, query.ErrUnavailable
	}

	if owner <= 0 || parentID <= 0 || offset < 0 || size < 1 || size > 100 {
		return port.BookListSnapshot{}, query.ErrInvalidArgument
	}

	result := port.BookListSnapshot{
		Items: make([]port.BookListItem, 0, int(size)),
	}

	args := []any{int64(owner), int64(parentID), offset, size}
	err := r.scope.ReadRows(ctx, r.pool, listBooksSQL, args, func(rows pgx.Rows) error {
		seen, sentinel := false, false

		for rows.Next() {
			var readCommitted, parentDeleted bool
			var parentData, itemData []byte
			var total int64

			if err := rows.Scan(&readCommitted, &parentData, &parentDeleted, &total, &itemData); err != nil {
				return err
			}

			if !readCommitted || total < 0 {
				return query.ErrUnavailable
			}

			found := len(parentData) != 0 && string(parentData) != "null"
			var parent accountstate.Scope
			if found {
				var row accountRow
				if err := json.Unmarshal(parentData, &row); err != nil {
					return err
				}

				parent = row.scope()
			}

			if seen && (result.Total != total || result.ParentFound != found ||
				result.ParentDeleted != parentDeleted || result.Parent != parent) {
				return query.ErrUnavailable
			}

			result.ParentFound, result.ParentDeleted, result.Parent = found, parentDeleted, parent
			result.Total = total

			if len(itemData) == 0 || string(itemData) == "null" {
				if seen {
					return query.ErrUnavailable
				}

				sentinel = true
			} else {
				if sentinel || !found || parentDeleted || len(result.Items) >= int(size) {
					return query.ErrUnavailable
				}

				var row bookRow
				if err := json.Unmarshal(itemData, &row); err != nil {
					return err
				}

				scope := domain.BookScope{
					ID:              ident.BookID(row.ID),
					AccountID:       ident.AccountID(row.AccountID),
					Owner:           ident.OwnerID(row.Owner),
					Venue:           row.Venue,
					Status:          row.Status,
					Generation:      row.Generation,
					ProductFamily:   row.ProductFamily,
					PositionMode:    row.PositionMode,
					SettlementAsset: row.SettlementAsset,
				}
				view := query.Book{
					ID:              strconv.FormatInt(row.ID, 10),
					AccountID:       strconv.FormatInt(row.AccountID, 10),
					Venue:           row.Venue,
					DisplayName:     row.DisplayName,
					ProductFamily:   row.ProductFamily,
					PositionMode:    row.PositionMode,
					SettlementAsset: row.SettlementAsset,
					ReviewTimezone:  row.ReviewTimezone,
					Status:          string(row.Status),
					CreatedAt:       row.CreatedAt,
				}
				result.Items = append(result.Items, port.BookListItem{Scope: scope, View: view})
			}

			seen = true
		}

		if err := rows.Err(); err != nil {
			return err
		}

		if !seen {
			return query.ErrUnavailable
		}

		return nil
	})
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			err = errors.Join(cause, err)
		}

		return port.BookListSnapshot{}, errors.Join(query.ErrUnavailable, err)
	}

	return result, nil
}
