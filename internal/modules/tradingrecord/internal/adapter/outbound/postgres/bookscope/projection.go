package bookscope

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"

const Columns = `id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,
review_timezone,status,deletion_generation,created_at,updated_at,version,latest_ledger_revision_id::text`

func Destinations(row *bookstate.Snapshot) []any {
	return []any{
		&row.ID,
		&row.AccountID,
		&row.Owner,
		&row.Venue,
		&row.DisplayName,
		&row.ProductFamily,
		&row.PositionMode,
		&row.SettlementAsset,
		&row.ReviewTimezone,
		&row.Status,
		&row.DeletionGeneration,
		&row.CreatedAt,
		&row.UpdatedAt,
		&row.Version,
		&row.LatestLedgerRevisionID,
	}
}
