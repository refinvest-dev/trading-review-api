// Package postgres reads the published results of Analysis Runs.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/adapter/postgres/runrow"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

var _ port.Reader = (*Reader)(nil)

// Reader uses the query transaction. Database failures are returned as they are, so the transaction
// owner can classify them.
type Reader struct {
	pool  *pgxpool.Pool
	scope *database.Scope
}

func New(pool *pgxpool.Pool, scope *database.Scope) *Reader { return &Reader{pool: pool, scope: scope} }

func (r *Reader) RequireSnapshot(ctx context.Context) error {
	snapshot, err := runrow.InSnapshot(ctx, r.pool, r.scope)
	if err == nil && !snapshot {
		return contract.ErrUnavailable
	}

	return err
}

func (r *Reader) FindByID(ctx context.Context, ownerID, runID int64) (domain.Run, bool, error) {
	return runrow.FindOwned(ctx, r.pool, r.scope, ownerID, runID)
}

func (r *Reader) PublishedResultByRunID(ctx context.Context, runID int64) (domain.PublishedResult, bool, error) {
	var result domain.PublishedResult
	found := false
	err := r.scope.ReadRows(ctx, r.pool, runrow.PublishedResults, []any{[]int64{runID}}, func(rows pgx.Rows) error {
		for rows.Next() {
			var err error
			if _, result, err = runrow.ScanPublishedResult(rows.Scan); err != nil {
				return err
			}
			found = true
		}
		return nil
	})

	return result, found, err
}

// The preview follows the stored UTF-16 key, which the index of the memberships also has.
const metricsSQL = `
SELECT m.metric_id,m.projection_json,
  (SELECT count(*) FROM trading_analysis_result_memberships c WHERE c.run_id=m.run_id AND c.metric_id=m.metric_id),
  preview.units,preview.roles,preview.reasons
FROM trading_analysis_result_metrics m
CROSS JOIN LATERAL (
  SELECT coalesce(array_agg(f.review_unit_id ORDER BY f.sort_key),'{}') AS units,
    coalesce(array_agg(f.role::text ORDER BY f.sort_key),'{}') AS roles,
    coalesce(array_agg(f.exclusion_reason ORDER BY f.sort_key),'{}') AS reasons
  FROM (SELECT sort_key,review_unit_id,role,exclusion_reason FROM trading_analysis_result_memberships
        WHERE run_id=m.run_id AND metric_id=m.metric_id ORDER BY sort_key LIMIT $3) f
) preview
WHERE m.run_id=$1 AND m.metric_id=ANY($2::text[])
ORDER BY m.metric_id COLLATE "C"`

func (r *Reader) MetricsByIDs(ctx context.Context, runID int64, metricIDs []string) ([]port.Metric, error) {
	metrics := make([]port.Metric, 0, len(metricIDs))
	err := r.scope.ReadRows(ctx, r.pool, metricsSQL, []any{runID, metricIDs, contract.MembershipPreview},
		func(rows pgx.Rows) error {
			for rows.Next() {
				var metric port.Metric
				var units, roles []string
				var reasons []*string
				if err := rows.Scan(&metric.ID, &metric.Projection, &metric.Memberships.Total,
					&units, &roles, &reasons); err != nil {
					return err
				}

				metric.Memberships.Items = make([]contract.Membership, 0, len(units))
				for i, unit := range units {
					metric.Memberships.Items = append(metric.Memberships.Items, contract.Membership{
						ReviewUnitID: unit, Role: roles[i], ExclusionReason: reasons[i],
					})
				}
				metrics = append(metrics, metric)
			}
			return nil
		})

	return metrics, err
}
