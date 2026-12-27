package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
)

const classifiedUnits = `SELECT review_unit_id,sort_key FROM trading_analysis_result_units
  WHERE run_id=$1 AND classified`

// A unit of a membership that has no row of its own keeps a null key, so that it is noticed and not left out.
const memberUnits = `SELECT m.review_unit_id,u.sort_key
  FROM (SELECT DISTINCT review_unit_id FROM trading_analysis_result_memberships
        WHERE run_id=$1 AND ($4='' OR metric_id=$4) AND ($5='' OR role=$5)) m
  LEFT JOIN trading_analysis_result_units u ON u.run_id=$1 AND u.review_unit_id=m.review_unit_id`

// The page and the count are of one evaluation of the set.
func unitPage(set string) string {
	return `WITH named AS MATERIALIZED (` + set + `)
SELECT (SELECT count(*) FROM named),(SELECT count(*) FROM named WHERE sort_key IS NULL),
  (SELECT coalesce(array_agg(p.review_unit_id ORDER BY p.sort_key),'{}')
   FROM (SELECT review_unit_id,sort_key FROM named ORDER BY sort_key LIMIT $2 OFFSET $3) p)`
}

func (r *Reader) UnitIDs(
	ctx context.Context, runID int64, set port.UnitSet, offset int64, limit int32,
) ([]string, int64, error) {
	query, args := unitPage(classifiedUnits), []any{runID, limit, offset}
	if set != (port.UnitSet{}) {
		query, args = unitPage(memberUnits), append(args, set.MetricID, set.Role)
	}

	var ids []string
	var total, unknown int64
	if err := r.scope.Scan(ctx, r.pool, query, args, &total, &unknown, &ids); err != nil {
		return nil, 0, err
	}
	if unknown != 0 {
		return nil, 0, contract.ErrIntegrity
	}

	return ids, total, nil
}

func (r *Reader) NamesUnit(ctx context.Context, runID int64, unitID string) (bool, error) {
	var named bool
	err := r.scope.Scan(ctx, r.pool, `SELECT EXISTS (
SELECT 1 FROM trading_analysis_result_units WHERE run_id=$1 AND review_unit_id=$2)`, []any{runID, unitID}, &named)

	return named, err
}

func (r *Reader) UnitMemberships(ctx context.Context, runID int64, unitID string) ([]contract.UnitMembership, error) {
	memberships := []contract.UnitMembership{}
	err := r.scope.ReadRows(ctx, r.pool, `SELECT metric_id,role,exclusion_reason
FROM trading_analysis_result_memberships WHERE run_id=$1 AND review_unit_id=$2 ORDER BY sort_key`,
		[]any{runID, unitID}, func(rows pgx.Rows) error {
			for rows.Next() {
				var membership contract.UnitMembership
				if err := rows.Scan(&membership.MetricID, &membership.Role, &membership.ExclusionReason); err != nil {
					return err
				}
				memberships = append(memberships, membership)
			}
			return nil
		})

	return memberships, err
}
