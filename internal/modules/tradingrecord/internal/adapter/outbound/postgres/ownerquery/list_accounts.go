package ownerquery

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var _ persistence.AccountListReader = (*Reader)(nil)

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

func (r *Reader) ListAccounts(ctx context.Context, owner account.OwnerID, offset int64, size int32) (persistence.AccountListSnapshot, error) {
	if r == nil {
		return persistence.AccountListSnapshot{}, query.ErrUnavailable
	}

	if owner <= 0 || offset < 0 || size < 1 || size > 100 {
		return persistence.AccountListSnapshot{}, query.ErrInvalidArgument
	}

	result := persistence.AccountListSnapshot{Items: make([]persistence.AccountListItem, 0, int(size))}
	err := r.scope.ReadRows(
		ctx,
		r.pool,
		listAccountsSQL,
		[]any{int64(owner), offset, size},
		func(rows pgx.Rows) error {
			seen, sentinel := false, false

			for rows.Next() {
				var readCommitted bool
				var total int64
				var id, ownerID, generation pgtype.Int8
				var venue, name, status pgtype.Text
				var createdAt pgtype.Timestamptz
				if err := rows.Scan(&readCommitted, &total, &id, &ownerID, &venue, &name, &status, &generation, &createdAt); err != nil {
					return err
				}

				if !readCommitted || total < 0 || (seen && result.Total != total) {
					return query.ErrUnavailable
				}

				result.Total = total
				if !id.Valid {
					if seen ||
						ownerID.Valid ||
						venue.Valid ||
						name.Valid ||
						status.Valid ||
						generation.Valid ||
						createdAt.Valid {
						return query.ErrUnavailable
					}

					sentinel = true
				} else {
					if sentinel ||
						!ownerID.Valid ||
						!venue.Valid ||
						!name.Valid ||
						!status.Valid ||
						!generation.Valid ||
						!createdAt.Valid ||
						createdAt.InfinityModifier != pgtype.Finite ||
						len(result.Items) >= int(size) {
						return query.ErrUnavailable
					}

					scope := account.Scope{
						ID:         account.ID(id.Int64),
						Owner:      account.OwnerID(ownerID.Int64),
						Venue:      venue.String,
						Status:     account.Status(status.String),
						Generation: generation.Int64,
					}
					view := query.Account{
						ID:          strconv.FormatInt(id.Int64, 10),
						Venue:       venue.String,
						DisplayName: name.String,
						Status:      status.String,
						CreatedAt:   createdAt.Time,
					}
					result.Items = append(result.Items, persistence.AccountListItem{Scope: scope, View: view})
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
		},
	)
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			err = errors.Join(cause, err)
		}

		return persistence.AccountListSnapshot{}, errors.Join(query.ErrUnavailable, err)
	}

	return result, nil
}
