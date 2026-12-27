package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

var _ port.AccountListReader = (*Reader)(nil)

const listAccountsSQL = `WITH visible AS (
SELECT a.id,a.owner_member_id,a.venue,a.display_name,a.status,a.deletion_generation,a.created_at
FROM trading_accounts a WHERE a.owner_member_id=$1 AND a.status IN ('ACTIVE','ARCHIVED')
AND NOT EXISTS(SELECT 1 FROM trading_deleted_resources d
WHERE d.owner_member_id=$1 AND d.target_type='TRADING_ACCOUNT' AND d.target_id=a.id)
), total AS (SELECT count(*) AS n FROM visible), page_items AS (
SELECT * FROM visible ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $2)
SELECT current_setting('transaction_isolation')='read committed',total.n,
p.id,p.owner_member_id,p.venue,p.display_name,p.status,p.deletion_generation,p.created_at
FROM total LEFT JOIN page_items p ON true ORDER BY p.created_at DESC,p.id DESC`

func (r *Reader) ListAccounts(ctx context.Context, owner ident.OwnerID, offset int64, size int32) (port.AccountListSnapshot, error) {
	if r == nil {
		return port.AccountListSnapshot{}, query.ErrUnavailable
	}

	if owner <= 0 || offset < 0 || size < 1 || size > 100 {
		return port.AccountListSnapshot{}, query.ErrInvalidArgument
	}

	page := accountListPage{size: int(size), items: make([]port.AccountListItem, 0, int(size))}
	args := []any{int64(owner), offset, size}
	err := r.scope.ReadRows(ctx, r.pool, listAccountsSQL, args, func(rows pgx.Rows) error {
		return readListRows(rows, page.readRow)
	})
	if err != nil {
		return port.AccountListSnapshot{}, listFailure(ctx, err)
	}

	return port.AccountListSnapshot{Items: page.items, Total: page.total}, nil
}

// accountListPage collects the rows of one page and refuses rows the query must not return.
type accountListPage struct {
	size  int
	items []port.AccountListItem
	total int64
	seen  bool
	empty bool
}

func (p *accountListPage) readRow(rows pgx.Rows) error {
	row, err := scanAccountListRow(rows)
	if err != nil {
		return err
	}

	return p.add(row)
}

func (p *accountListPage) add(row accountListRow) error {
	if !row.readCommitted || row.total < 0 {
		return query.ErrUnavailable
	}
	// Every row repeats the total, and the row of an empty page is the only one.
	if p.seen && (p.empty || p.total != row.total) {
		return query.ErrUnavailable
	}

	first := !p.seen
	p.seen, p.total = true, row.total

	if row.blank() {
		if !first {
			return query.ErrUnavailable
		}

		p.empty = true
		return nil
	}

	if !row.complete() || len(p.items) >= p.size {
		return query.ErrUnavailable
	}

	p.items = append(p.items, row.item())
	return nil
}

type accountListRow struct {
	readCommitted         bool
	total                 int64
	id, owner, generation pgtype.Int8
	venue, name, status   pgtype.Text
	createdAt             pgtype.Timestamptz
}

func scanAccountListRow(rows pgx.Rows) (accountListRow, error) {
	var row accountListRow
	err := rows.Scan(
		&row.readCommitted,
		&row.total,
		&row.id,
		&row.owner,
		&row.venue,
		&row.name,
		&row.status,
		&row.generation,
		&row.createdAt,
	)
	return row, err
}

func (r accountListRow) blank() bool {
	return !r.id.Valid &&
		!r.owner.Valid &&
		!r.venue.Valid &&
		!r.name.Valid &&
		!r.status.Valid &&
		!r.generation.Valid &&
		!r.createdAt.Valid
}

func (r accountListRow) complete() bool {
	return r.id.Valid &&
		r.owner.Valid &&
		r.venue.Valid &&
		r.name.Valid &&
		r.status.Valid &&
		r.generation.Valid &&
		r.createdAt.Valid &&
		r.createdAt.InfinityModifier == pgtype.Finite
}

func (r accountListRow) item() port.AccountListItem {
	stored := accountRow{
		ID:          r.id.Int64,
		Owner:       r.owner.Int64,
		Venue:       r.venue.String,
		DisplayName: r.name.String,
		Status:      lifecycle.Status(r.status.String),
		Generation:  r.generation.Int64,
		CreatedAt:   r.createdAt.Time,
	}
	return port.AccountListItem{Scope: stored.scope(), View: stored.view()}
}
