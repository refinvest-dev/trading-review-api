package importing

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// CheckRecovery verifies the current connection can see and change the required
// relations. It performs no candidate claims, migrations or table writes.
func (j RawCandidateJournal) CheckRecovery(ctx context.Context) error {
	return j.run(ctx, func(ctx context.Context, scope *database.Scope) error {
		var ready bool
		err := scope.Scan(ctx, j.pool, `
WITH relations AS (
    SELECT 'trading_raw_upload_candidates'::regclass AS journal,
           'trading_source_artifacts'::regclass AS artifacts,
           'trading_deleted_resources'::regclass AS tombstones
)
SELECT NOT row_security_active(journal) AND NOT row_security_active(artifacts) AND NOT row_security_active(tombstones)
   AND has_table_privilege(journal,'DELETE')
   AND (SELECT bool_and(has_column_privilege(journal,column_name,'SELECT'))
        FROM unnest(ARRAY['storage_id','object_key','expires_at','discard','owner_member_id','trading_book_id','import_session_id']) AS required(column_name))
   AND (SELECT bool_and(has_column_privilege(tombstones,column_name,'SELECT'))
        FROM unnest(ARRAY['owner_member_id','target_type','target_id']) AS required(column_name))
   AND has_column_privilege(journal,'discard','UPDATE') AND has_column_privilege(journal,'expires_at','UPDATE')
   AND has_column_privilege(artifacts,'id','SELECT') AND has_column_privilege(artifacts,'object_key','SELECT')
FROM relations`, nil, &ready)
		if err != nil {
			return safe(err)
		}
		if !ready {
			return importartifact.ErrUnavailable
		}
		return nil
	})
}
