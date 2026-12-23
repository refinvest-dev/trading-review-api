package importcreate_test

import (
	"encoding/json"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The section hash of a supplement without rows, from the JCS text of the empty object.
const emptySupplementHash = "b6eb757705fa0c70582029e2e9d3301cc47b08c6a820c6a97698cea99a2429de"

// withoutReviewUnits turns the V2 oracle into a result that reconstructed no review unit.
func withoutReviewUnits(t *testing.T) func(object) {
	return func(d object) {
		manifest := d["reconciliationManifest"].(object)
		manifest["reviewUnits"] = []any{}
		d["analyticsInputSupplement"].(object)["reviewUnitEngineInputs"] = []any{}
		for _, counts := range []any{d["counts"], manifest["counts"], d["resultDigestManifest"].(object)["counts"]} {
			for _, name := range []string{"reviewUnitCount", "positionAllocationCount", "excludedReviewUnitCount"} {
				counts.(object)[name] = json.Number("0")
			}
		}
		empty, err := canonicaljson.Hash([]any{})
		if err != nil {
			t.Fatal(err)
		}
		for _, digest := range items(d["sectionDigests"]) {
			switch digest["sectionType"] {
			case sectionReviewUnits:
				digest["itemCount"], digest["sectionHash"] = json.Number("0"), empty
			case normalizationrun.AnalyticsInputSupplement:
				digest["sectionHash"] = emptySupplementHash
			}
		}
	}
}

// storedSupplement rebuilds the supplement section from the published rows and returns its hash with the digest
// the Revision keeps for it.
func storedSupplement(t *testing.T, r resultRig) (rows int, rebuilt, kept string) {
	t.Helper()
	var stored string
	if err := r.pool.QueryRow(r.ctx, `
SELECT (SELECT count(*) FROM trading_ledger_analytics_supplement s WHERE s.revision_id=v.id),
  jsonb_build_object('schemaVersion','TRADING_ANALYTICS_INPUT_SUPPLEMENT_V1','reviewUnitEngineInputs',
    COALESCE((SELECT jsonb_agg(s.engine_input_json ORDER BY s.review_unit_id COLLATE "C")
      FROM trading_ledger_analytics_supplement s WHERE s.revision_id=v.id),'[]'::jsonb))::text,
  (SELECT d->>'sectionHash' FROM jsonb_array_elements(v.section_digests_json) d
    WHERE d->>'sectionType'=$1)
FROM trading_ledger_revisions v WHERE v.result_schema_version=$2 AND v.result_hash_specification_version=$3`,
		normalizationrun.AnalyticsInputSupplement, normalizationrun.ResultPinV2.SchemaVersion, normalizationrun.ResultPinV2.HashSpecificationVersion).
		Scan(&rows, &stored, &kept); err != nil {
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
	return rows, rebuilt, kept
}

func TestResultV2PublicationStoresOneSupplementRowPerReviewUnit(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(object)
		rows int
	}{
		"one excluded unit": {nil, 1},
		"no review unit":    {withoutReviewUnits(t), 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultV2Rig(t, tc.edit)
			r.mustReceive(t, true)
			got := r.received(t)
			if got.dispatch != "PUBLISHED" || got.session != "ACCEPTED" || got.staging != "" || got.items != 0 {
				t.Fatalf("%+v", got)
			}
			rows, rebuilt, kept := storedSupplement(t, r)
			if rows != tc.rows || rows != r.count(t, `SELECT count(*) FROM trading_ledger_review_units`) ||
				rebuilt != kept {
				t.Fatal(rows, rebuilt, kept)
			}
			if d := r.ack(t); d.status != "PENDING" || d.disposition != "PERSISTED" {
				t.Fatalf("%+v", d)
			}
			if rows == 0 {
				return
			}
			if _, err := r.pool.Exec(r.ctx,
				`UPDATE trading_ledger_analytics_supplement SET engine_input_json='{}'`); err == nil {
				t.Fatal("a published supplement row was changed")
			}
		})
	}
}

// A refused insert and a row that goes missing both take the whole publication back, and the kept stage publishes
// once afterwards.
func TestResultV2PublicationIsTakenBackWithItsSupplement(t *testing.T) {
	for name, body := range map[string]string{
		"insert refused": `RAISE EXCEPTION 'injected';`,
		"row missing":    `RETURN NULL;`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultV2Rig(t, nil)
			r.ddl(t, `CREATE FUNCTION break_supplement() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN `+body+` END; $$`)
			r.ddl(t, `CREATE TRIGGER break_supplement BEFORE INSERT ON trading_ledger_analytics_supplement
FOR EACH ROW EXECUTE FUNCTION break_supplement()`)
			r.mustReceive(t, true)
			r.mustHavePublishedNothing(t)
			if got := r.received(t); got.dispatch != "RESULT_READY" || got.last != "TEMPORARY_DEPENDENCY_FAILURE" ||
				got.session != "VALIDATING" || got.items == 0 || got.leased {
				t.Fatalf("%+v", got)
			}

			r.ddl(t, `DROP TRIGGER break_supplement ON trading_ledger_analytics_supplement`)
			r.due(t)
			r.mustReceive(t, true)
			if got := r.received(t); got.session != "ACCEPTED" || r.results.fetches != 1 {
				t.Fatalf("%+v fetches=%d", got, r.results.fetches)
			}
			if rows, rebuilt, kept := storedSupplement(t, r); rows != 1 || rebuilt != kept ||
				r.count(t, `SELECT count(*) FROM trading_ledger_revisions`) != 1 {
				t.Fatal(rows, rebuilt, kept)
			}
		})
	}
}
