package postgres

import (
	"context"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
)

// The ordinals of a whole result are 0 to its count, so a page is a range of them.
const pairPage = `
SELECT coalesce((SELECT projection_json FROM trading_analysis_result_metrics WHERE run_id=$1 AND metric_id=$2),''),
  stored.total,stored.next,
  (SELECT coalesce(array_agg(pair_json ORDER BY ordinal),'{}') FROM trading_analysis_result_pairs
   WHERE run_id=$1 AND ordinal>=$3::bigint AND ordinal<$3::bigint+$4::bigint)
FROM (SELECT count(*) AS total,coalesce(max(ordinal)+1,0) AS next
      FROM trading_analysis_result_pairs WHERE run_id=$1) stored`

func (r *Reader) PairPage(
	ctx context.Context, runID int64, metricID string, offset int64, limit int32,
) (port.PairPage, error) {
	var page port.PairPage
	var next int64
	if err := r.scope.Scan(ctx, r.pool, pairPage, []any{runID, metricID, offset, limit},
		&page.Projection, &page.Total, &next, &page.Pairs); err != nil {
		return port.PairPage{}, err
	}
	// Otherwise a pair is missing between others, and the pages after it would be shifted.
	if next != page.Total {
		return port.PairPage{}, contract.ErrIntegrity
	}

	return page, nil
}
