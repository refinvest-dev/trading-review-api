package normalization

import (
	"context"
	"errors"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// The verified rows go into the new Revision as they were staged (ADR-070). $1 is the Revision, $2 the Run.
const insertSupplement = `
INSERT INTO trading_ledger_analytics_supplement (revision_id,review_unit_id,engine_input_json)
SELECT $1::uuid,item_identity,item_json FROM trading_normalization_staged_items
WHERE run_id=$2::uuid AND section_type='` + domain.AnalyticsInputSupplementRows + `'`

// A V2 Revision keeps one row for every review unit it counts. $1 is the Revision.
const supplementComplete = `
SELECT (SELECT count(*) FROM trading_ledger_analytics_supplement WHERE revision_id=$1::uuid)
  =(counts_json->>'reviewUnitCount')::bigint
FROM trading_ledger_revisions WHERE id=$1::uuid`

// errSupplementIncomplete judges the write and not the result, so it carries no result code and is retried.
var errSupplementIncomplete = errors.New("normalization supplement rows differ from the review units")

// publishSupplement stores the supplement after the review units it refers to.
func (s *DispatchStore) publishSupplement(ctx context.Context, revision, runID string) error {
	if _, err := s.scope.Exec(ctx, s.pool, insertSupplement, revision, runID); err != nil {
		return err
	}
	var complete bool
	if err := s.scope.Scan(ctx, s.pool, supplementComplete, []any{revision}, &complete); err != nil {
		return err
	}
	if !complete {
		return errSupplementIncomplete
	}
	return nil
}

// The rows of the Run's supplement. Their own format was already checked, so arrays and fields are present.
const supplementRows = `(SELECT item_identity AS unit_id,item_json AS row FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='` + domain.AnalyticsInputSupplementRows + `') s`

const reviewUnits = `(SELECT item_identity AS unit_id,item_json AS unit FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='` + domain.ReviewUnits + `') u`

// record joins the canonical record an ID names.
func record(alias, id string) string {
	return `trading_normalization_staged_items ` + alias + ` ON ` + alias + `.run_id=$1::uuid AND ` + alias +
		`.section_type='` + domain.CanonicalRecords + `' AND ` + alias + `.item_identity=` + id
}

// publicAllocations and extraAllocations pair each allocation with its unit.
const publicAllocations = `(SELECT item_identity AS unit_id,a.value AS public FROM trading_normalization_staged_items
  CROSS JOIN LATERAL jsonb_array_elements(item_json->'allocations') a(value)
  WHERE run_id=$1::uuid AND section_type='` + domain.ReviewUnits + `') p`

const extraAllocations = `(SELECT item_identity AS unit_id,a.value AS extra FROM trading_normalization_staged_items
  CROSS JOIN LATERAL jsonb_array_elements(item_json->'allocationEvidence') a(value)
  WHERE run_id=$1::uuid AND section_type='` + domain.AnalyticsInputSupplementRows + `') e`

const allocationPairs = extraAllocations + ` JOIN ` + publicAllocations + `
  ON p.unit_id=e.unit_id AND p.public->>'allocationId'=e.extra->>'allocationId'`

// supplementChecks run in order; a true row means the check's failure. $1 is the run.
var supplementChecks = []struct{ code, query string }{
	// An allocation belongs to one unit.
	{domain.ItemConflict, `SELECT 1 FROM ` + extraAllocations + `
GROUP BY e.extra->>'allocationId' HAVING count(*)>1`},
	// Rows and review units are one to one, and the flag follows the unit's capability.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + supplementRows + ` FULL JOIN ` + reviewUnits + ` ON u.unit_id=s.unit_id
WHERE s.unit_id IS NULL OR u.unit_id IS NULL
  OR (s.row->>'stableEpisodeTimeAvailable')::boolean
    IS DISTINCT FROM jsonb_exists(u.unit->'capability','STABLE_EPISODE_TIME')`},
	// The unit's evidence is records of this result for the unit's instrument.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + supplementRows + ` JOIN ` + reviewUnits + ` ON u.unit_id=s.unit_id
CROSS JOIN LATERAL jsonb_array_elements_text(s.row->'evidenceRecordIds') evidence(id)
LEFT JOIN ` + record("r", "evidence.id") + `
WHERE r.item_identity IS NULL OR r.item_json->>'instrumentId' IS DISTINCT FROM u.unit->>'instrumentId'`},
	// A position summary among them is explained by a match or an issue that names the record and the unit.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + supplementRows + `
CROSS JOIN LATERAL jsonb_array_elements_text(s.row->'evidenceRecordIds') evidence(id)
JOIN ` + record("r", "evidence.id") + `
WHERE r.item_json->>'recordType'='VENUE_POSITION_SUMMARY' AND NOT EXISTS (
  SELECT 1 FROM trading_normalization_staged_items x WHERE x.run_id=$1::uuid
    AND x.section_type IN ('` + domain.ReconciliationMatches + `','` + domain.ReconciliationIssues + `')
    AND x.item_json->>'summaryRecordId'=evidence.id
    AND (x.item_json->>'reviewUnitId'=s.unit_id
      OR COALESCE(jsonb_exists(x.item_json->'candidateReviewUnitIds',s.unit_id),false)))`},
	// Supplement and public allocations are one to one inside their unit, and a public amount is the same one.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + extraAllocations + ` FULL JOIN ` + publicAllocations + `
  ON p.unit_id=e.unit_id AND p.public->>'allocationId'=e.extra->>'allocationId'
WHERE e.extra IS NULL OR p.public IS NULL
  OR (p.public->'allocatedFee'<>'null'::jsonb AND p.public->'allocatedFee'<>e.extra->'allocatedFee')
  OR (p.public->'allocatedReportedPnl'<>'null'::jsonb
    AND p.public->'allocatedReportedPnl'<>e.extra->'allocatedReportedPnl')`},
	// The three records are the allocation's execution, its fee and its PnL.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + allocationPairs + `
LEFT JOIN ` + record("x", "p.public->>'recordId'") + `
WHERE x.item_identity IS NULL OR x.item_json->>'recordType'<>'EXECUTION'
  OR NULLIF(x.item_json->>'sourceExecutionKey','') IS NULL
  OR NOT jsonb_exists(e.extra->'evidenceRecordIds',x.item_identity)
  OR (SELECT array_agg(r.item_json->>'recordType' ORDER BY r.item_json->>'recordType' COLLATE "C")
    FROM jsonb_array_elements_text(e.extra->'evidenceRecordIds') evidence(id)
    JOIN ` + record("r", "evidence.id") + `
    WHERE r.item_json->>'instrumentId'=x.item_json->>'instrumentId'
      AND r.item_json->>'sourceExecutionKey'=x.item_json->>'sourceExecutionKey')
    IS DISTINCT FROM ARRAY['EXECUTION','FEE','VENUE_REPORTED_PNL']`},
	// Currencies follow the records, and the PnL currency also the instrument's settlement asset.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + extraAllocations + `
CROSS JOIN LATERAL jsonb_array_elements_text(e.extra->'evidenceRecordIds') evidence(id)
JOIN ` + record("r", "evidence.id") + `
WHERE (r.item_json->>'recordType'='FEE'
    AND r.item_json->'sourceAmount'->>'currency' IS DISTINCT FROM e.extra->'allocatedFee'->>'currency')
  OR (r.item_json->>'recordType'='VENUE_REPORTED_PNL' AND (
    r.item_json->'realizedPnl'->>'currency' IS DISTINCT FROM e.extra->'allocatedReportedPnl'->>'currency'
    OR NOT EXISTS (SELECT 1 FROM trading_normalization_runs n
      CROSS JOIN LATERAL jsonb_array_elements(n.instrument_terms_json) t(value)
      WHERE n.id=$1::uuid AND t.value->>'instrumentId'=r.item_json->>'instrumentId'
        AND t.value->>'settlementAsset'=e.extra->'allocatedReportedPnl'->>'currency')))`},
}
