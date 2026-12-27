// Package ownerquery implements only owner-filtered read snapshots of existing Trading Review tables.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

// Typed JSON fields preserve int64 exactly; they are private SQL projections, never HTTP models.
type accountRow struct {
	ID          int64            `json:"id"`
	Owner       int64            `json:"owner_member_id"`
	Venue       string           `json:"venue"`
	DisplayName string           `json:"display_name"`
	Status      lifecycle.Status `json:"status"`
	Generation  int64            `json:"deletion_generation"`
	CreatedAt   time.Time        `json:"created_at"`
}

func (r accountRow) scope() accountstate.Scope {
	return accountstate.Scope{
		ID:         ident.AccountID(r.ID),
		Owner:      ident.OwnerID(r.Owner),
		Venue:      r.Venue,
		Status:     r.Status,
		Generation: r.Generation,
	}
}

func (r accountRow) view() query.Account {
	return query.Account{
		ID:          strconv.FormatInt(r.ID, 10),
		Venue:       r.Venue,
		DisplayName: r.DisplayName,
		Status:      string(r.Status),
		CreatedAt:   r.CreatedAt,
	}
}

type bookRow struct {
	accountRow
	AccountID       int64  `json:"account_id"`
	ProductFamily   string `json:"product_family"`
	PositionMode    string `json:"position_mode"`
	SettlementAsset string `json:"settlement_asset"`
	ReviewTimezone  string `json:"review_timezone"`
}

func (r bookRow) scope() domain.BookScope {
	return domain.BookScope{
		ID:              ident.BookID(r.ID),
		AccountID:       ident.AccountID(r.AccountID),
		Owner:           ident.OwnerID(r.Owner),
		Venue:           r.Venue,
		Status:          r.Status,
		Generation:      r.Generation,
		ProductFamily:   r.ProductFamily,
		PositionMode:    r.PositionMode,
		SettlementAsset: r.SettlementAsset,
	}
}

func (r bookRow) view() query.Book {
	return query.Book{
		ID:              strconv.FormatInt(r.ID, 10),
		AccountID:       strconv.FormatInt(r.AccountID, 10),
		Venue:           r.Venue,
		DisplayName:     r.DisplayName,
		ProductFamily:   r.ProductFamily,
		PositionMode:    r.PositionMode,
		SettlementAsset: r.SettlementAsset,
		ReviewTimezone:  r.ReviewTimezone,
		Status:          string(r.Status),
		CreatedAt:       r.CreatedAt,
	}
}

// hasRow reports whether row_to_json had a row to write.
func hasRow(data []byte) bool {
	return len(data) != 0 && string(data) != "null"
}

func failure(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}

	return query.ErrUnavailable
}

const accountSQL = `WITH a AS (
SELECT id,owner_member_id,venue,display_name,status,deletion_generation,created_at
FROM trading_accounts WHERE id=$1 AND owner_member_id=$2)
SELECT current_setting('transaction_isolation')='read committed',row_to_json(a), EXISTS(SELECT 1 FROM trading_deleted_resources
WHERE owner_member_id=$2 AND target_type='TRADING_ACCOUNT' AND target_id=$1)
FROM (SELECT 1) seed LEFT JOIN a ON true`

func (r *Reader) Account(ctx context.Context, owner ident.OwnerID, id ident.AccountID) (port.AccountSnapshot, error) {
	var data []byte
	var readCommitted, deleted bool
	if err := r.scope.Scan(ctx, r.pool, accountSQL, []any{int64(id), int64(owner)}, &readCommitted, &data, &deleted); err != nil {
		return port.AccountSnapshot{}, failure(err)
	}

	if !readCommitted {
		return port.AccountSnapshot{}, query.ErrUnavailable
	}

	result := port.AccountSnapshot{Deleted: deleted}
	if !hasRow(data) {
		return result, nil
	}

	var row accountRow
	if err := json.Unmarshal(data, &row); err != nil {
		return port.AccountSnapshot{}, query.ErrUnavailable
	}

	result.Found = true
	result.Scope = row.scope()
	result.View = row.view()
	return result, nil
}

const bookSQL = `WITH b AS (
SELECT id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,deletion_generation,created_at
FROM trading_books WHERE id=$1 AND owner_member_id=$2), a AS (
SELECT a.id,a.owner_member_id,a.venue,a.display_name,a.status,a.deletion_generation,a.created_at
FROM trading_accounts a JOIN b ON a.id=b.account_id AND a.owner_member_id=b.owner_member_id)
SELECT current_setting('transaction_isolation')='read committed',row_to_json(b),row_to_json(a),
EXISTS(SELECT 1 FROM trading_deleted_resources WHERE owner_member_id=$2 AND target_type='TRADING_BOOK' AND target_id=$1),
EXISTS(SELECT 1 FROM trading_deleted_resources d JOIN b ON d.target_id=b.account_id
WHERE d.owner_member_id=$2 AND d.target_type='TRADING_ACCOUNT')
FROM (SELECT 1) seed LEFT JOIN b ON true LEFT JOIN a ON true`

func (r *Reader) Book(ctx context.Context, owner ident.OwnerID, id ident.BookID) (port.BookSnapshot, error) {
	var data, parentData []byte
	var readCommitted, deleted, parentDeleted bool
	if err := r.scope.Scan(
		ctx,
		r.pool,
		bookSQL,
		[]any{int64(id), int64(owner)},
		&readCommitted,
		&data,
		&parentData,
		&deleted,
		&parentDeleted,
	); err != nil {
		return port.BookSnapshot{}, failure(err)
	}

	if !readCommitted {
		return port.BookSnapshot{}, query.ErrUnavailable
	}

	result := port.BookSnapshot{Deleted: deleted, ParentDeleted: parentDeleted}
	if !hasRow(data) {
		return result, nil
	}

	var row bookRow
	if err := json.Unmarshal(data, &row); err != nil {
		return port.BookSnapshot{}, query.ErrUnavailable
	}

	result.Found = true
	result.Scope = row.scope()
	if hasRow(parentData) {
		var parent accountRow
		if err := json.Unmarshal(parentData, &parent); err != nil {
			return port.BookSnapshot{}, query.ErrUnavailable
		}

		result.ParentFound = true
		result.Parent = parent.scope()
	}

	if row.ReviewTimezone == "" {
		return port.BookSnapshot{}, query.ErrUnavailable
	}

	result.View = row.view()
	return result, nil
}
