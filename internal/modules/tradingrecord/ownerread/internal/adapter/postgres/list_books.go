package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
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

	page := bookListPage{size: int(size), items: make([]port.BookListItem, 0, int(size))}
	args := []any{int64(owner), int64(parentID), offset, size}
	err := r.scope.ReadRows(ctx, r.pool, listBooksSQL, args, func(rows pgx.Rows) error {
		return readListRows(rows, page.readRow)
	})
	if err != nil {
		return port.BookListSnapshot{}, listFailure(ctx, err)
	}

	return port.BookListSnapshot{
		ParentFound:   page.parent.found,
		ParentDeleted: page.parent.deleted,
		Parent:        page.parent.scope,
		Items:         page.items,
		Total:         page.total,
	}, nil
}

// bookListPage collects the rows of one page and refuses rows the query must not return.
type bookListPage struct {
	size   int
	items  []port.BookListItem
	total  int64
	parent bookListParent
	seen   bool
	empty  bool
}

type bookListParent struct {
	found   bool
	deleted bool
	scope   accountstate.Scope
}

func (p *bookListPage) readRow(rows pgx.Rows) error {
	var row bookListRow
	if err := rows.Scan(&row.readCommitted, &row.parentData, &row.parentDeleted, &row.total, &row.itemData); err != nil {
		return err
	}

	return p.add(row)
}

func (p *bookListPage) add(row bookListRow) error {
	if !row.readCommitted || row.total < 0 {
		return query.ErrUnavailable
	}

	parent, err := row.parent()
	if err != nil {
		return err
	}
	// Every row repeats the total and the parent, and the row of an empty page is the only one.
	if p.seen && (p.empty || p.total != row.total || p.parent != parent) {
		return query.ErrUnavailable
	}

	first := !p.seen
	p.seen, p.total, p.parent = true, row.total, parent

	if !hasRow(row.itemData) {
		if !first {
			return query.ErrUnavailable
		}

		p.empty = true
		return nil
	}

	if !parent.found || parent.deleted || len(p.items) >= p.size {
		return query.ErrUnavailable
	}

	item, err := row.item()
	if err != nil {
		return err
	}

	p.items = append(p.items, item)
	return nil
}

type bookListRow struct {
	readCommitted bool
	parentData    []byte
	parentDeleted bool
	total         int64
	itemData      []byte
}

func (r bookListRow) parent() (bookListParent, error) {
	if !hasRow(r.parentData) {
		return bookListParent{deleted: r.parentDeleted}, nil
	}

	var stored accountRow
	if err := json.Unmarshal(r.parentData, &stored); err != nil {
		return bookListParent{}, err
	}

	return bookListParent{found: true, deleted: r.parentDeleted, scope: stored.scope()}, nil
}

func (r bookListRow) item() (port.BookListItem, error) {
	var stored bookRow
	if err := json.Unmarshal(r.itemData, &stored); err != nil {
		return port.BookListItem{}, err
	}

	return port.BookListItem{Scope: stored.scope(), View: stored.view()}, nil
}
