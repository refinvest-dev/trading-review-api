package importcreate_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// Unit U14: the ReviewUnits a published result names, over TLS on the production composition. The acceptance
// criteria are ARQ-A05 and ARQ-A06 of the design; the tests of the other result reads also cover these two.

const (
	analysisUnitsScope = "trading-review:analysis:review-units:list"
	analysisUnitScope  = "trading-review:analysis:review-unit:read"
)

var membershipRoles = []string{"SUBJECT", "COMPARISON", "EXCLUDED", "RELATION_CANDIDATE", "RELATED_ENTRY",
	"PRIOR_BASELINE", "SELECTION_BOUNDARY"}

func unitList(query string) resultRead {
	return resultRead{"units", analysisUnitsScope, "/review-units" + query}
}

func oneUnit(id string) resultRead {
	return resultRead{"unit", analysisUnitScope, "/review-units/" + url.PathEscape(id)}
}

// everyRead is each operation that reads a result, on what showable stores.
func everyRead() []resultRead {
	return append(resultReads(), unitList(""), oneUnit("unit-10"), pairList(""), evidenceOf("unit-10", ""))
}

// storeUnit writes a unit to the analysed Revision, with members the public schema does not have, and to the result.
func (a analysisRig) storeUnit(t *testing.T, runID int64, id string, classified bool) {
	t.Helper()
	a.ledgerUnit(t, id, `{"openedAt":"2026-01-02T10:00:01Z","closedAt":null,
"initialQuantity":{"value":"123456789012345678901234567890.12","sourceScale":2},
"netTradingPnl":{"amount":"0","currency":"USDT","sourceScale":8}}`)
	a.exec(t, `INSERT INTO trading_analysis_result_units (run_id,review_unit_id,sort_key,classified)
VALUES ($1,$2,$3,$4)`, runID, id, utf16Key(id), classified)
}

func (a analysisRig) ledgerUnit(t *testing.T, id, values string) {
	t.Helper()
	a.exec(t, `INSERT INTO trading_ledger_review_units (revision_id,review_unit_id,unit_json)
VALUES ($1::uuid,$2,jsonb_build_object('reviewUnitId',$2::text,'type','FUTURES_POSITION_EPISODE',
'instrumentId','instrument','direction','SHORT','outcomeClassification','BREAKEVEN','reconstructionStatus','COMPLETE',
'reconciliationStatus','EXACT','capability','["FEES"]'::jsonb,'exclusionReasons','["ONGOING_EPISODE"]'::jsonb,
'allocations','[{"allocationId":"private"}]'::jsonb,'later','private') || $3::text::jsonb)
ON CONFLICT (revision_id,review_unit_id) DO UPDATE SET unit_json=excluded.unit_json`, a.revision, id, values)
}

// unitsOf are the units the result has a classification for, in the order of the received payload.
func (s analysisHTTP) unitsOf(t *testing.T, runID int64) []string {
	t.Helper()
	var ids []string
	for _, item := range s.payload(t, runID)["outcomeClassifications"].([]any) {
		ids = append(ids, item.(map[string]any)["reviewUnitId"].(string))
	}
	if len(ids) == 0 {
		t.Fatal("the result classifies no unit")
	}

	return ids
}

func (s analysisHTTP) payload(t *testing.T, runID int64) map[string]any {
	t.Helper()
	var payload []byte
	if err := s.pool.QueryRow(s.ctx, `SELECT string_agg(content,''::bytea ORDER BY ordinal)
FROM trading_analysis_result_chunks WHERE run_id=$1`, runID).Scan(&payload); err != nil {
		t.Fatal(err)
	}

	return exactObject(t, payload)
}

// expectedUnit is the public form of a unit as the Revision stores it.
func (s analysisHTTP) expectedUnit(t *testing.T, runID int64, id string) map[string]any {
	t.Helper()
	var stored string
	if err := s.pool.QueryRow(s.ctx, `SELECT u.unit_json::text FROM trading_analysis_runs a
JOIN trading_ledger_review_units u ON u.revision_id=a.ledger_revision_id
WHERE a.id=$1 AND u.review_unit_id=$2`, runID, id).Scan(&stored); err != nil {
		t.Fatal(id, err)
	}
	unit := exactObject(t, []byte(stored))

	return map[string]any{
		"id": id, "analysisRunId": strconv.FormatInt(runID, 10), "type": unit["type"],
		"instrumentIds": []any{unit["instrumentId"]}, "direction": unit["direction"], "openedAt": unit["openedAt"],
		"closedAt": unit["closedAt"], "initialQuantity": unit["initialQuantity"],
		"initialNotional": unit["initialNotional"],
		"outcome": map[string]any{"classification": unit["outcomeClassification"],
			"netTradingPnl": unit["netTradingPnl"], "fundingTreatment": "EXCLUDED"},
		"reconstructionStatus": unit["reconstructionStatus"], "reconciliationStatus": unit["reconciliationStatus"],
		"capability": unit["capability"], "dataQuality": unit["exclusionReasons"],
	}
}

// mustShowUnits compares every set of the list and every unit it returned with the received payload and the
// Revision, and not with the rows the operations read.
func (s analysisHTTP) mustShowUnits(t *testing.T, runID int64) {
	t.Helper()
	id := strconv.FormatInt(runID, 10)
	sets := map[string][]string{"": s.unitsOf(t, runID)}
	for _, metric := range resultMetrics {
		sets["metricId="+metric] = nil
		for _, role := range membershipRoles {
			sets["membershipRole="+role] = nil
			sets["metricId="+metric+"&membershipRole="+role] = nil
		}
	}
	for _, item := range s.payload(t, runID)["evidenceMembership"].([]any) {
		membership := item.(map[string]any)
		metric, role := "metricId="+membership["metricId"].(string), "membershipRole="+membership["role"].(string)
		for _, set := range []string{metric, role, metric + "&" + role} {
			sets[set] = append(sets[set], membership["reviewUnitId"].(string))
		}
	}

	expected := map[string]any{}
	nonempty := 0
	for query, want := range sets {
		slices.SortFunc(want, compareUTF16)
		want = slices.Compact(want)
		got := []any{}
		for page := 0; page == 0 || len(got) < len(want); page++ {
			body := exactObject(t, s.shown(t,
				unitList(strings.TrimSuffix(fmt.Sprintf("?page=%d&size=100&%s", page, query), "&")), id))
			items := body["items"].([]any)
			if body["total"] != json.Number(strconv.Itoa(len(want))) || len(body) != 4 || len(want) > 0 && len(items) == 0 {
				t.Fatal(query, page, "total", body["total"], "want", len(want))
			}
			got = append(got, items...)
		}
		wantItems := []any{}
		for _, unit := range want {
			if expected[unit] == nil {
				expected[unit] = s.expectedUnit(t, runID, unit)
			}
			wantItems = append(wantItems, expected[unit])
		}
		if !reflect.DeepEqual(got, wantItems) {
			t.Fatalf("%s = %.2000v\nwant %.2000v", query, got, wantItems)
		}
		if len(want) > 0 {
			nonempty++
		}
	}
	if nonempty < 4 {
		t.Fatal("the result has too few sets to compare", nonempty)
	}
	for unit, want := range expected {
		if got := exactObject(t, s.shown(t, oneUnit(unit), id)); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s = %v\nwant %v", unit, got, want)
		}
	}
	// Every item above has one of the shapes of these.
	s.exact(t, unitList("?size=100"), id)
	s.exact(t, oneUnit(sets[""][0]), id)
}

func compareUTF16(a, b string) int {
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

func numbered(first, last int) []string {
	var ids []string
	for n := first; n <= last; n++ {
		ids = append(ids, "unit-"+strconv.Itoa(n))
	}

	return ids
}

// ARQ-A05 and ARQ-A06.
func TestAnalysisUnitReadsSelectAndOrder(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	s.showable(t, run.ID)
	id := strconv.FormatInt(run.ID, 10)
	const wide, astral, odd = "unit-\uff5e", "unit-\U0001f600", "unit/1 %2F?#&"
	// A second membership of a unit in the same Metric, and a unit whose ID needs every escape.
	s.exec(t, `INSERT INTO trading_analysis_result_memberships
(run_id,membership_id,sort_key,metric_id,role,review_unit_id) VALUES ($1,'again',$2,$3,'RELATED_ENTRY','unit-10'),
($1,'odd',$4,$3,'SELECTION_BOUNDARY',$5)`, run.ID, utf16Key("again"), metricReentry, utf16Key("odd"), odd)
	s.storeUnit(t, run.ID, odd, false)
	// One the Revision has and the result does not name.
	s.ledgerUnit(t, "unit-free", `{}`)

	list := func(query string, total int, want ...string) {
		t.Helper()
		body := exactObject(t, s.shown(t, unitList(query), id))
		got := []string{}
		for _, item := range body["items"].([]any) {
			got = append(got, item.(map[string]any)["id"].(string))
		}
		if body["total"] != json.Number(strconv.Itoa(total)) || !slices.Equal(got, want) {
			t.Fatalf("%s = %v of %v, want %v of %d", query, got, body["total"], want, total)
		}
	}
	list("", 20, numbered(10, 29)...)
	list("?metricId="+metricReentry, 21, append(numbered(10, 29), odd)[:20]...)
	list("?metricId="+metricReentry+"&page=1", 21, odd)
	list("?metricId="+metricHolding+"&size=100", 21, append(numbered(10, 28), astral, wide)...)
	// The page ends between two IDs that code point order would swap.
	list("?metricId="+metricHolding+"&size=20", 21, append(numbered(10, 28), astral)...)
	list("?metricId="+metricHolding+"&size=20&page=1", 21, wide)
	list("?metricId="+metricExposure, 0)
	list("?membershipRole=SUBJECT&size=100", 21, append(numbered(10, 29), wide)...)
	list("?membershipRole=PRIOR_BASELINE", 1, astral)
	list("?membershipRole=COMPARISON", 0)
	list("?membershipRole=SUBJECT&metricId="+metricHolding, 1, wide)
	list("?membershipRole=RELATED_ENTRY&metricId="+metricReentry, 1, "unit-10")
	list("?membershipRole=RELATED_ENTRY&metricId="+metricHolding, 0)

	list("?page=0&size=1", 20, "unit-10")
	list("?page=19&size=1", 20, "unit-29")
	list("?page=2&size=7", 20, numbered(24, 29)...)
	for _, beyond := range []string{"?page=20&size=1", "?page=1", "?page=1&size=100", "?page=2147483647&size=100"} {
		list(beyond, 20)
	}
	for _, malformed := range []string{"?size=101", "?size=0", "?page=-1", "?metricId=UNKNOWN", "?membershipRole=subject",
		"?metricId=", "?membershipRole=SUBJECT&membershipRole=SUBJECT"} {
		s.readResult(t, unitList(malformed), id, 400, "REQUEST_INVALID")
		s.readResult(t, unitList(malformed), "1", 400, "REQUEST_INVALID")
	}

	for _, named := range []string{"unit-10", wide, astral, odd} {
		if got := s.exact(t, oneUnit(named), id); !reflect.DeepEqual(got, s.expectedUnit(t, run.ID, named)) {
			t.Fatal(named, got)
		}
	}
	for _, unnamed := range []string{"unit-free", "unit-1", "UNIT-10", "unit-10 ", "unit\x00", "\xff"} {
		s.readResult(t, oneUnit(unnamed), id, 404, "RESOURCE_NOT_FOUND")
	}

	// A page that lost a unit is a fault. One that never had it is not touched.
	s.exec(t, `DELETE FROM trading_ledger_review_units WHERE review_unit_id='unit-29'`)
	s.readResult(t, unitList("?page=1&size=10"), id, 500, "INTERNAL_ERROR")
	s.readResult(t, oneUnit("unit-29"), id, 500, "INTERNAL_ERROR")
	list("?size=10", 20, numbered(10, 19)...)
	// A membership whose unit the result does not list is noticed on every page of its sets.
	s.exec(t, `DELETE FROM trading_analysis_result_units WHERE review_unit_id=$1`, wide)
	s.readResult(t, unitList("?membershipRole=SUBJECT&size=1"), id, 500, "INTERNAL_ERROR")
	s.readResult(t, unitList("?metricId="+metricHolding+"&page=9"), id, 500, "INTERNAL_ERROR")
	list("?membershipRole=PRIOR_BASELINE", 1, astral)

	// Another owner's unit is not there for this Run's owner either.
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+oneUnit("unit-10").suffix, s.foreign(analysisUnitScope), ""),
		404, "RESOURCE_NOT_FOUND")
}
