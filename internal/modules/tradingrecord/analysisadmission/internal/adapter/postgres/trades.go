package postgres

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// CountTrades reads the times as the published units spell them. A unit that is still open has no closedAt.
// jsonb_to_record unpacks each stored unit once; an operator for each time would unpack it again.
func (s *Store) CountTrades(ctx context.Context, revisionID string, period contract.Period) (int64, error) {
	var count int64
	err := s.scope.Scan(ctx, s.pool, `
SELECT count(*) FROM trading_ledger_review_units u
CROSS JOIN LATERAL jsonb_to_record(u.unit_json) AS unit("openedAt" timestamptz,"closedAt" timestamptz)
WHERE u.revision_id=$1::uuid AND (unit."openedAt">=$2 AND unit."openedAt"<$3
  OR unit."closedAt">=$2 AND unit."closedAt"<$3)`,
		[]any{revisionID, period.StartInclusive, period.EndExclusive}, &count)

	return count, err
}
