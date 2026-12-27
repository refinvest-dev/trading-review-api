package postgres

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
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

// publicAllocations and extraAllocations pair each allocation with its unit.
const publicAllocations = `(SELECT item_identity AS unit_id,a.value AS public FROM trading_normalization_staged_items
  CROSS JOIN LATERAL jsonb_array_elements(item_json->'allocations') a(value)
  WHERE run_id=$1::uuid AND section_type='` + domain.ReviewUnits + `') p`

const extraAllocations = `(SELECT item_identity AS unit_id,a.value AS extra FROM trading_normalization_staged_items
  CROSS JOIN LATERAL jsonb_array_elements(item_json->'allocationEvidence') a(value)
  WHERE run_id=$1::uuid AND section_type='` + domain.AnalyticsInputSupplementRows + `') e`

// carried gives each referring row (key, ref) the value of the named row (key, value) with its key, or NULL when
// no row has it. A named key is unique and its value not NULL. The two sides are sorted together rather than
// joined: staged rows have no planner statistics, and a join planned as nested loops takes time that grows with the
// square of the result.
func carried(named, referring string) string {
	return `(SELECT key,ref,value FROM (
  SELECT key,ref,is_referring,first_value(value) OVER (PARTITION BY key ORDER BY value IS NULL) AS value FROM (
    SELECT key,NULL::jsonb AS ref,value,false AS is_referring FROM (` + named + `) n
    UNION ALL
    SELECT key,ref,NULL,true FROM (` + referring + `) r) sides) sorted
WHERE is_referring) c`
}

// namedUnits and namedRecords are what the checks read of the row an ID names.
const namedUnits = `SELECT item_identity AS key,jsonb_build_object('instrumentId',item_json->>'instrumentId') AS value
  FROM trading_normalization_staged_items WHERE run_id=$1::uuid AND section_type='` + domain.ReviewUnits + `'`

const namedRecords = `SELECT item_identity AS key,jsonb_build_object('type',item_json->>'recordType',
    'instrument',item_json->>'instrumentId','execution',item_json->>'sourceExecutionKey',
    'fee',item_json->'sourceAmount'->>'currency','pnl',item_json->'realizedPnl'->>'currency') AS value
  FROM trading_normalization_staged_items WHERE run_id=$1::uuid AND section_type='` + domain.CanonicalRecords + `'`

// namedExtraAllocations and referringPublicAllocations pair the two allocations of one unit and ID. The IDs of the
// supplement are unique once the first check passed, and an allocation without one names nothing.
const namedExtraAllocations = `SELECT jsonb_build_array(unit_id,extra->>'allocationId') AS key,
  COALESCE(extra->'evidenceRecordIds','[]'::jsonb) AS value
  FROM ` + extraAllocations + ` WHERE extra->>'allocationId' IS NOT NULL`

const referringPublicAllocations = `SELECT jsonb_build_array(unit_id,public->>'allocationId') AS key,
  to_jsonb(public->>'recordId') AS ref FROM ` + publicAllocations

// explanations are the (record, unit) pairs that matches and issues name. The units are the named one and the
// candidates: the strings of an array or a lone string, and the keys of an object, as jsonb_exists reads them. Only a
// match has the form of its candidates checked.
const explanations = `SELECT x.item_json->>'summaryRecordId',named.unit_id FROM trading_normalization_staged_items x
    CROSS JOIN LATERAL (
      SELECT x.item_json->>'reviewUnitId'
      UNION ALL
      SELECT id#>>'{}' FROM jsonb_path_query(x.item_json->'candidateReviewUnitIds','$[*]') id
      WHERE jsonb_typeof(id)='string'
      UNION ALL
      SELECT jsonb_object_keys(x.item_json->'candidateReviewUnitIds')
      WHERE jsonb_typeof(x.item_json->'candidateReviewUnitIds')='object') named(unit_id)
    WHERE x.run_id=$1::uuid
      AND x.section_type IN ('` + domain.ReconciliationMatches + `','` + domain.ReconciliationIssues + `')`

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
	{domain.EvidenceInvalid, `SELECT 1 FROM (
  SELECT evidence.id,value->>'instrumentId' FROM ` + carried(namedUnits,
		`SELECT unit_id AS key,row->'evidenceRecordIds' AS ref FROM `+supplementRows) + `
  CROSS JOIN LATERAL jsonb_array_elements_text(ref) evidence(id)
  WHERE value IS NOT NULL
  EXCEPT
  SELECT item_identity,item_json->>'instrumentId' FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='` + domain.CanonicalRecords + `') unmatched`},
	// A position summary among them is explained by a match or an issue that names the record and the unit. The
	// pairs that no row names are taken first, and then those of them whose record is a summary.
	{domain.EvidenceInvalid, `SELECT 1 FROM (
  SELECT record_id FROM (
    SELECT evidence.id AS record_id,s.unit_id FROM ` + supplementRows + `
    CROSS JOIN LATERAL jsonb_array_elements_text(s.row->'evidenceRecordIds') evidence(id)
    EXCEPT
    ` + explanations + `) unexplained
  INTERSECT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='` + domain.CanonicalRecords + `'
    AND item_json->>'recordType'='VENUE_POSITION_SUMMARY') summaries`},
	// What no allocation names of the unit's evidence is a position summary (ADR-108). How many there are is a rule
	// of the row.
	{domain.EvidenceInvalid, `SELECT 1 FROM (
  SELECT record_id FROM (
    SELECT s.unit_id,evidence.id AS record_id FROM ` + supplementRows + `
    CROSS JOIN LATERAL jsonb_array_elements_text(s.row->'evidenceRecordIds') evidence(id)
    EXCEPT
    SELECT e.unit_id,evidence.id FROM ` + extraAllocations + `
    CROSS JOIN LATERAL jsonb_array_elements_text(e.extra->'evidenceRecordIds') evidence(id)) unallocated
  EXCEPT
  SELECT item_identity FROM trading_normalization_staged_items
  WHERE run_id=$1::uuid AND section_type='` + domain.CanonicalRecords + `'
    AND item_json->>'recordType'='VENUE_POSITION_SUMMARY') other_records`},
	// Supplement and public allocations are one to one inside their unit, and a public amount is the same one.
	{domain.EvidenceInvalid, `SELECT 1 FROM ` + extraAllocations + ` FULL JOIN ` + publicAllocations + `
  ON p.unit_id=e.unit_id AND p.public->>'allocationId'=e.extra->>'allocationId'
WHERE e.extra IS NULL OR p.public IS NULL
  OR (p.public->'allocatedFee'<>'null'::jsonb AND p.public->'allocatedFee'<>e.extra->'allocatedFee')
  OR (p.public->'allocatedReportedPnl'<>'null'::jsonb
    AND p.public->'allocatedReportedPnl'<>e.extra->'allocatedReportedPnl')`},
	// The three records are the allocation's execution, its fee and its PnL. A member is a record the allocation's
	// evidence names; those of the execution's instrument and key have to be one of each type.
	{domain.EvidenceInvalid, `WITH pair AS MATERIALIZED (
  SELECT row_number() OVER () AS n,ref#>>'{}' AS record_id,value AS ids
  FROM ` + carried(namedExtraAllocations, referringPublicAllocations) + `
  WHERE value IS NOT NULL),
named AS MATERIALIZED (
  SELECT ref,value AS record FROM ` + carried(namedRecords, `
    SELECT record_id AS key,
      jsonb_build_object('pair',n,'execution',true,'listed',jsonb_exists(ids,record_id)) AS ref FROM pair
    UNION ALL
    SELECT evidence.id,jsonb_build_object('pair',n,'execution',false) FROM pair
    CROSS JOIN LATERAL jsonb_array_elements_text(ids) evidence(id)`) + `)
SELECT 1 FROM named WHERE ref->>'execution'='true' AND (record IS NULL OR record->>'type'<>'EXECUTION'
  OR NULLIF(record->>'execution','') IS NULL OR ref->>'listed' IS DISTINCT FROM 'true')
UNION ALL
SELECT 1 FROM (
  SELECT ref->>'pair',record->>'instrument',record->>'execution' FROM named WHERE ref->>'execution'='true'
  EXCEPT
  SELECT ref->>'pair',record->>'instrument',record->>'execution' FROM named
  WHERE ref->>'execution'='false' AND record->>'instrument' IS NOT NULL AND record->>'execution' IS NOT NULL
  GROUP BY 1,2,3
  HAVING array_agg(record->>'type' ORDER BY record->>'type' COLLATE "C")
    =ARRAY['EXECUTION','FEE','VENUE_REPORTED_PNL']) unmatched`},
	// Currencies follow the records, and the PnL currency also the instrument's settlement asset. A term without an
	// instrument or an asset allows nothing, which EXCEPT would otherwise match with a missing one.
	{domain.EvidenceInvalid, `WITH named AS MATERIALIZED (
  SELECT ref,value AS record FROM ` + carried(namedRecords, `
    SELECT evidence.id AS key,jsonb_build_object('fee',extra->'allocatedFee'->>'currency',
      'pnl',extra->'allocatedReportedPnl'->>'currency') AS ref FROM `+extraAllocations+`
    CROSS JOIN LATERAL jsonb_array_elements_text(extra->'evidenceRecordIds') evidence(id)`) + `)
SELECT 1 FROM named WHERE (record->>'type'='FEE' AND record->>'fee' IS DISTINCT FROM ref->>'fee')
  OR (record->>'type'='VENUE_REPORTED_PNL' AND record->>'pnl' IS DISTINCT FROM ref->>'pnl')
UNION ALL
SELECT 1 FROM (
  SELECT record->>'instrument',ref->>'pnl' FROM named WHERE record->>'type'='VENUE_REPORTED_PNL'
  EXCEPT
  SELECT t.value->>'instrumentId',t.value->>'settlementAsset' FROM trading_normalization_runs n
  CROSS JOIN LATERAL jsonb_array_elements(n.instrument_terms_json) t(value)
  WHERE n.id=$1::uuid AND t.value->>'instrumentId' IS NOT NULL AND t.value->>'settlementAsset' IS NOT NULL
) unlisted`},
}
