package importcreate_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The same Sessions as the V1 overlap documents, written as V2 by testdata/generate_overlapping_import.py.
const overlapV2Path = "testdata/overlapping-import-v2.json"

// publishTwoSessionsV2 publishes two admitted V2 Sessions of one Book that hold the same first trades.
func publishTwoSessionsV2(t *testing.T) (resultRig, int64) {
	t.Helper()
	r := newResultRigAdmitting(t, normalizationrun.ResultPinV2)
	r.serve(t, documentOf(t, overlapV2Path, "first"), r.compute.requests()[0], r.current(t).job)
	r.mustReceive(t, true)
	second := r.addSession(t, r.book, 2, documentOf(t, overlapV2Path, "overlapping"))
	r.mustReceive(t, true)
	r.mustBeAccepted(t, r.session, second)
	return r, second
}

func (r resultRig) mustBeAccepted(t *testing.T, sessions ...int64) {
	t.Helper()
	for _, session := range sessions {
		if got := r.outcome(t, session); got != (sessionOutcome{"ACCEPTED", "", "PUBLISHED"}) {
			t.Fatalf("Session %d: %+v", session, got)
		}
	}
}

func (r resultRig) revisionOf(t *testing.T, session int64) string {
	t.Helper()
	var revision string
	if err := r.pool.QueryRow(r.ctx, `SELECT id::text FROM trading_ledger_revisions WHERE import_session_id=$1`,
		session).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	return revision
}

// supplements is every stored supplement row, grouped by its Revision. It reads the table alone, so a row that
// outlives its Revision is still seen.
func (r resultRig) supplements(t *testing.T) map[string]string {
	t.Helper()
	rows, err := r.pool.Query(r.ctx, `
SELECT revision_id::text,string_agg(review_unit_id||' '||engine_input_json::text, E'\n' ORDER BY review_unit_id)
FROM trading_ledger_analytics_supplement GROUP BY revision_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	stored := map[string]string{}
	for rows.Next() {
		var revision, content string
		if err := rows.Scan(&revision, &content); err != nil {
			t.Fatal(err)
		}
		stored[revision] = content
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return stored
}

// Every record a supplement names must be a member of its own Revision, through evidence of that Revision's Session.
const supplementReferences = `
WITH named AS (
    SELECT s.revision_id,jsonb_array_elements_text(s.engine_input_json->'evidenceRecordIds') AS record_id
    FROM trading_ledger_analytics_supplement s
    UNION ALL
    SELECT s.revision_id,jsonb_array_elements_text(a->'evidenceRecordIds')
    FROM trading_ledger_analytics_supplement s, jsonb_array_elements(s.engine_input_json->'allocationEvidence') a
)
SELECT count(*),count(*) FILTER (WHERE e.import_session_id=v.import_session_id)
FROM named n
JOIN trading_ledger_revisions v ON v.id=n.revision_id
LEFT JOIN trading_ledger_revision_records m ON m.revision_id=n.revision_id AND m.record_id=n.record_id
LEFT JOIN trading_source_evidence_snapshots e
    ON e.trading_book_id=m.trading_book_id AND e.snapshot_id=m.source_evidence_snapshot_id
WHERE v.import_session_id=$1`

// NV2-A13: two Sessions that hold the same trade each keep a supplement that leads to their own evidence.
func TestResultV2OfTwoSessionsKeepsItsOwnSupplement(t *testing.T) {
	r, second := publishTwoSessionsV2(t)

	for name, session := range map[string]int64{"first": r.session, "overlapping": second} {
		var named, own int
		if err := r.pool.QueryRow(r.ctx, supplementReferences, session).Scan(&named, &own); err != nil {
			t.Fatal(err)
		}
		if named == 0 || own != named {
			t.Fatalf("%s: %d of %d named records lead to the Session's own evidence", name, own, named)
		}

		var rows, units int
		var rebuilt, kept string
		rows, units, rebuilt, kept = r.supplementOf(t, session)
		if want := len(items(documentOf(t, overlapV2Path, name)["reconciliationManifest"].(object)["reviewUnits"])); rows != want || units != want || want == 0 {
			t.Fatal(name, rows, units, want)
		}
		if rebuilt != kept {
			t.Fatal(name, "section hash", rebuilt, kept)
		}
	}

	// The overlap is real: both supplements name records with the same ID.
	if shared := r.count(t, `
SELECT count(*) FROM (
    SELECT jsonb_array_elements_text(s.engine_input_json->'evidenceRecordIds')
    FROM trading_ledger_analytics_supplement s GROUP BY 1 HAVING count(DISTINCT s.revision_id)=2
) shared`); shared == 0 {
		t.Fatal("the Sessions share no record")
	}
}

// supplementOf rebuilds one Session's supplement section from its rows.
func (r resultRig) supplementOf(t *testing.T, session int64) (rows, units int, rebuilt, kept string) {
	t.Helper()
	var stored string
	if err := r.pool.QueryRow(r.ctx, `
SELECT (SELECT count(*) FROM trading_ledger_analytics_supplement s WHERE s.revision_id=v.id),
  (SELECT count(*) FROM trading_ledger_review_units u WHERE u.revision_id=v.id),
  jsonb_build_object('schemaVersion','TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1','reviewUnitEngineInputs',
    COALESCE((SELECT jsonb_agg(s.engine_input_json ORDER BY s.review_unit_id COLLATE "C")
      FROM trading_ledger_analytics_supplement s WHERE s.revision_id=v.id),'[]'::jsonb))::text,
  (SELECT d->>'sectionHash' FROM jsonb_array_elements(v.section_digests_json) d WHERE d->>'sectionType'=$2)
FROM trading_ledger_revisions v WHERE v.import_session_id=$1`, session, normalizationrun.AnalyticsInputSupplement).
		Scan(&rows, &units, &stored, &kept); err != nil {
		t.Fatal(err)
	}
	decoded, err := canonicaljson.Decode(stored)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := testsupport.Normalize(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt, err = canonicaljson.Hash(normalized); err != nil {
		t.Fatal(err)
	}
	return rows, units, rebuilt, kept
}
