package importcreate_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	recordreview "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisreview"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The evidence of a unit (ADR-108), over TLS on the production composition. The tests of the other result reads
// also cover this one.

const analysisEvidenceScope = "trading-review:analysis:review-unit-evidence:read"

func evidenceOf(unit, query string) resultRead {
	return resultRead{"evidence", analysisEvidenceScope, "/review-units/" + url.PathEscape(unit) + "/evidence" + query}
}

// allocationID orders the last two of the stored allocations differently in UTF-16 and by code point.
func allocationID(unit string, n, count int) string {
	switch n {
	case count - 2:
		return unit + ":\U0001f600"
	case count - 1:
		return unit + ":\uff5e"
	}

	return fmt.Sprintf("%s:%06d", unit, n)
}

// storeEvidence gives a unit of the analysed Revision its allocations and their evidence, as publication stores them.
// The records of every third allocation come from three rows and those of the others from one, as in a trade history.
func (a analysisRig) storeEvidence(t *testing.T, unit string, count int) {
	t.Helper()
	type object = map[string]any
	var tradeFile, positionFile string
	var lastRow int
	if err := a.pool.QueryRow(a.ctx, `SELECT min(d.id) FILTER (WHERE d.artifact_role='TRADE_HISTORY')::text,
min(d.id) FILTER (WHERE d.artifact_role='POSITION_HISTORY')::text,
(SELECT max(source_row_number) FROM trading_source_evidence_snapshots)
FROM trading_source_artifacts d JOIN trading_ledger_revisions r ON r.import_session_id=d.import_session_id
WHERE r.id=$1::uuid`, a.revision).Scan(&tradeFile, &positionFile, &lastRow); err != nil {
		t.Fatal(err)
	}

	rows, records := []object{}, []object{}
	source := func(id, file string, more object) string {
		row := object{"snapshotId": id, "coreArtifactId": file, "artifactRole": "TRADE_HISTORY",
			"sourceRowNumber": lastRow + 1 + len(rows), "sourceRowHash": strings.Repeat("ab", 32), "dialect": "BINANCE_TRADE_V1",
			"maskingPolicyVersion": "SOURCE_EVIDENCE_MASK_V1", "allowlistedFields": []object{
				{"name": "Price", "value": "1,234.50"}, {"name": "Side", "value": "BUY"}},
			"capturedAt": "2026-01-02T10:00:01.123456Z"}
		overlay(row, more)
		rows = append(rows, row)
		return id
	}
	record := func(id, recordType, row string, more object) string {
		value := object{"recordId": id, "recordType": recordType, "sourceEvidenceSnapshotId": row,
			"instrumentId": "instrument", "recordHash": strings.Repeat("0", 64)}
		overlay(value, more)
		records = append(records, value)
		return id
	}

	published, evidence, unitRecords := []object{}, []object{}, []string{}
	for n := range count {
		id := allocationID(unit, n, count)
		number := strconv.Itoa(n)
		masked := object{"maskedTradeId": "tra_" + number, "maskedOrderId": "ord_" + number}
		first := source(id+":row-2", tradeFile, masked)
		second, third := first, first
		if n%3 == 1 {
			second, third = source(id+":row-3", tradeFile, masked), source(id+":row-1", tradeFile, masked)
		}
		at := object{"occurredAt": "2026-01-02T10:00:01Z"}
		execution := record(id+":z-execution", "EXECUTION", first, object{"occurredAt": "2026-01-02T10:00:01Z",
			"price": object{"value": "123456789012345678901234567890.10", "sourceScale": 2}})
		all := []string{execution, record(id+":fee", "FEE", second, at), record(id+":pnl", "VENUE_REPORTED_PNL", third, at)}
		slices.SortFunc(all, compareUTF16)
		unitRecords = append(unitRecords, all...)
		fee := object{"amount": "0", "currency": "BNB", "sourceScale": 8}
		item := object{"allocationId": id, "recordId": execution, "reviewUnitId": unit, "action": "REVERSAL_OPEN",
			"allocatedQuantity": object{"value": "0.10", "sourceScale": 2}, "allocatedFee": fee}
		if n%2 == 0 {
			item["allocatedReportedPnl"] = object{"amount": "-0.5", "currency": "USDT", "sourceScale": 1}
		}
		published = append(published, item)
		evidence = append(evidence, object{"allocationId": id, "evidenceRecordIds": all, "allocatedFee": fee,
			"allocatedReportedPnl": object{"amount": "9", "currency": "USDT", "sourceScale": 0}})
	}
	row := source(unit+":position", positionFile, object{"artifactRole": "POSITION_HISTORY"})
	unitRecords = append(unitRecords, record(unit+":summary", "VENUE_POSITION_SUMMARY", row, object{
		"openedAt": "2026-01-02T10:00:01Z", "closedAt": "2026-01-03T10:00:01Z", "sourceStatus": "CLOSED"}))
	slices.SortFunc(unitRecords, compareUTF16)

	text := func(value any) string {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// A repeated fixture finds its records there.
	store := func(statement string, args ...any) {
		t.Helper()
		if _, err := a.pool.Exec(a.ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	store(`INSERT INTO trading_source_evidence_snapshots (trading_book_id,import_session_id,snapshot_id,
source_artifact_id,source_row_number,evidence_schema_version,masking_policy_version,evidence_json)
SELECT r.trading_book_id,r.import_session_id,e->>'snapshotId',(e->>'coreArtifactId')::bigint,
(e->>'sourceRowNumber')::bigint,'SOURCE_EVIDENCE_V1',e->>'maskingPolicyVersion',e
FROM trading_ledger_revisions r,jsonb_array_elements($2::text::jsonb) e WHERE r.id=$1::uuid ON CONFLICT DO NOTHING`,
		a.revision, text(rows))
	store(`INSERT INTO trading_records (trading_book_id,record_id,source_evidence_snapshot_id,record_hash,record_json)
SELECT r.trading_book_id,e->>'recordId',e->>'sourceEvidenceSnapshotId',md5(e->>'recordId')||md5(e->>'recordId'),e
FROM trading_ledger_revisions r,jsonb_array_elements($2::text::jsonb) e WHERE r.id=$1::uuid ON CONFLICT DO NOTHING`,
		a.revision, text(records))
	store(`INSERT INTO trading_ledger_revision_records
(revision_id,trading_book_id,record_id,semantic_order_key,source_evidence_snapshot_id)
SELECT r.id,r.trading_book_id,e->>'recordId',e->>'recordId',e->>'sourceEvidenceSnapshotId'
FROM trading_ledger_revisions r,jsonb_array_elements($2::text::jsonb) e WHERE r.id=$1::uuid ON CONFLICT DO NOTHING`,
		a.revision, text(records))
	store(`UPDATE trading_ledger_review_units SET unit_json=jsonb_set(unit_json,'{allocations}',$3::text::jsonb)
WHERE revision_id=$1::uuid AND review_unit_id=$2`, a.revision, unit, text(published))
	store(`DELETE FROM trading_ledger_analytics_supplement WHERE revision_id=$1::uuid AND review_unit_id=$2`,
		a.revision, unit)
	store(`INSERT INTO trading_ledger_analytics_supplement VALUES ($1::uuid,$2,$3::text::jsonb)`, a.revision, unit,
		text(object{"reviewUnitId": unit, "stableEpisodeTimeAvailable": true, "evidenceRecordIds": unitRecords,
			"allocationEvidence": evidence}))
}

// expectedEvidence is the whole evidence of a unit as the received payload and the stored Revision have it: the
// values beside the items, and the items.
func (s analysisHTTP) expectedEvidence(t *testing.T, runID int64, unitID string) (map[string]any, []any) {
	t.Helper()
	var revision, version, unitText, inputText string
	if err := s.pool.QueryRow(s.ctx, `SELECT r.id::text,
r.target_version_set_json->'reconstruction'->>'evidenceSchemaVersion',u.unit_json::text,x.engine_input_json::text
FROM trading_analysis_runs a JOIN trading_ledger_revisions r ON r.id=a.ledger_revision_id
JOIN trading_ledger_review_units u ON u.revision_id=r.id AND u.review_unit_id=$2
JOIN trading_ledger_analytics_supplement x ON x.revision_id=r.id AND x.review_unit_id=$2 WHERE a.id=$1`, runID, unitID).
		Scan(&revision, &version, &unitText, &inputText); err != nil {
		t.Fatal(unitID, err)
	}
	rows, err := s.pool.Query(s.ctx, `SELECT m.record_id,t.record_json::text,e.evidence_json::text,d.retention_status
FROM trading_ledger_revision_records m
JOIN trading_records t USING (trading_book_id,record_id,source_evidence_snapshot_id)
JOIN trading_source_evidence_snapshots e
  ON e.trading_book_id=m.trading_book_id AND e.snapshot_id=m.source_evidence_snapshot_id
JOIN trading_source_artifacts d ON d.id=e.source_artifact_id WHERE m.revision_id=$1::uuid`, revision)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	records, sources := map[string]map[string]any{}, map[string]map[string]any{}
	for rows.Next() {
		var id, record, source, state string
		if err := rows.Scan(&id, &record, &source, &state); err != nil {
			t.Fatal(err)
		}
		stored, row := exactObject(t, []byte(record)), exactObject(t, []byte(source))
		records[id] = map[string]any{"recordId": id, "recordType": stored["recordType"], "occurredAt": stored["occurredAt"],
			"openedAt": stored["openedAt"], "closedAt": stored["closedAt"], "price": stored["price"],
			"sourceEvidenceSnapshotId": stored["sourceEvidenceSnapshotId"]}
		sources[id] = map[string]any{"id": row["snapshotId"], "artifactId": row["coreArtifactId"],
			"artifactRole": row["artifactRole"], "sourceRowNumber": row["sourceRowNumber"],
			"sourceRowHash": row["sourceRowHash"], "dialect": row["dialect"], "evidenceKind": "RETAINED_SNAPSHOT",
			"rawAvailability": "AVAILABLE", "rawReparseAvailable": state == "ACTIVE",
			"maskingPolicyVersion": row["maskingPolicyVersion"], "maskedTradeId": row["maskedTradeId"],
			"maskedOrderId": row["maskedOrderId"], "allowlistedFields": row["allowlistedFields"],
			"capturedAt": row["capturedAt"]}
		if state == "DELETED" {
			sources[id]["rawAvailability"] = "DELETED"
		}
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}

	input := exactObject(t, []byte(inputText))
	allocated := map[string]bool{}
	evidence := map[string][]any{}
	for _, item := range input["allocationEvidence"].([]any) {
		allocation := item.(map[string]any)
		evidence[allocation["allocationId"].(string)] = allocation["evidenceRecordIds"].([]any)
		for _, id := range allocation["evidenceRecordIds"].([]any) {
			allocated[id.(string)] = true
		}
	}
	direct := []any{}
	for _, id := range input["evidenceRecordIds"].([]any) {
		if !allocated[id.(string)] {
			direct = append(direct, map[string]any{"tradingRecord": records[id.(string)], "sourceEvidence": sources[id.(string)]})
		}
	}

	items := []any{}
	for _, item := range exactObject(t, []byte(unitText))["allocations"].([]any) {
		allocation := item.(map[string]any)
		id := allocation["allocationId"].(string)
		byType, bySource := map[any]map[string]any{}, map[string]any{}
		for _, record := range evidence[id] {
			byType[records[record.(string)]["recordType"]] = records[record.(string)]
			source := sources[record.(string)]
			bySource[source["id"].(string)] = source
		}
		shown := []any{}
		for _, name := range sortedNames(bySource) {
			shown = append(shown, bySource[name])
		}
		items = append(items, map[string]any{"allocationId": id, "allocation": map[string]any{
			"tradingRecordId": allocation["recordId"], "action": allocation["action"],
			"allocatedQuantity": allocation["allocatedQuantity"], "allocatedFee": allocation["allocatedFee"],
			"allocatedReportedPnl": allocation["allocatedReportedPnl"]},
			"records": []any{byType["EXECUTION"], byType["FEE"], byType["VENUE_REPORTED_PNL"]}, "sourceEvidence": shown})
	}
	slices.SortFunc(items, func(a, b any) int {
		return compareUTF16(a.(map[string]any)["allocationId"].(string), b.(map[string]any)["allocationId"].(string))
	})

	return map[string]any{"analysisRunId": strconv.FormatInt(runID, 10), "reviewUnitId": unitID,
		"ledgerRevisionId": revision, "evidenceSchemaVersion": version, "directEvidence": direct,
		"total": json.Number(strconv.Itoa(len(items)))}, items
}

func sortedNames(object map[string]any) []string {
	names := []string{}
	for name := range object {
		names = append(names, name)
	}
	slices.SortFunc(names, compareUTF16)

	return names
}

// mustShowEvidence compares the evidence of every unit of a received result with its payload and the Revision, and
// expects the trade history in the given state. The position history is kept.
func (s analysisHTTP) mustShowEvidence(t *testing.T, runID int64, tradeHistory string) {
	t.Helper()
	id := strconv.FormatInt(runID, 10)
	memberships, listed := map[string]map[string]any{}, map[string]map[string][]any{}
	for _, item := range s.payload(t, runID)["evidenceMembership"].([]any) {
		membership := item.(map[string]any)
		unit := membership["reviewUnitId"].(string)
		if memberships[unit] == nil {
			memberships[unit] = map[string]any{}
		}
		memberships[unit][membership["membershipId"].(string)] = map[string]any{"metricId": membership["metricId"],
			"role": membership["role"], "exclusionReason": membership["exclusionReason"]}
		listed[unit] = map[string][]any{}
		for _, name := range []string{"allocationRecordIds", "canonicalRecordIds", "sourceEvidenceSnapshotIds"} {
			listed[unit][name] = membership[name].([]any)
		}
	}

	allocations, directs := 0, 0
	for _, unit := range s.unitsOf(t, runID) {
		want, items := s.expectedEvidence(t, runID, unit)
		shown := []any{}
		for _, membership := range sortedNames(memberships[unit]) {
			shown = append(shown, memberships[unit][membership])
		}
		want["memberships"] = shown
		seen := map[string][]string{}
		see := func(record, source map[string]any) {
			seen["canonicalRecordIds"] = append(seen["canonicalRecordIds"], record["recordId"].(string))
			seen["sourceEvidenceSnapshotIds"] = append(seen["sourceEvidenceSnapshotIds"], record["sourceEvidenceSnapshotId"].(string))
			availability := "AVAILABLE"
			if source["artifactRole"] == "TRADE_HISTORY" {
				availability = tradeHistory
			}
			if source["rawAvailability"] != availability || source["rawReparseAvailable"] != (availability == "AVAILABLE") {
				t.Fatal(unit, "original file", source)
			}
		}

		for _, size := range []int{1, 100} {
			for page := 0; page == 0 || page*size < len(items); page++ {
				query := fmt.Sprintf("?page=%d&size=%d", page, size)
				want["page"], want["size"] = json.Number(strconv.Itoa(page)), json.Number(strconv.Itoa(size))
				want["items"] = items[page*size : min(page*size+size, len(items))]
				got := exactObject(t, s.shown(t, evidenceOf(unit, query), id))
				if !reflect.DeepEqual(got, want) {
					gotText, _ := json.Marshal(got)
					wantText, _ := json.Marshal(want)
					t.Fatalf("%s%s = %.3000s\nwant %.3000s", unit, query, gotText, wantText)
				}
				if size == 1 {
					continue
				}
				// Every ID a membership of the unit lists is found on its pages, and no other.
				for _, item := range got["items"].([]any) {
					allocation := item.(map[string]any)
					allocations++
					seen["allocationRecordIds"] = append(seen["allocationRecordIds"], allocation["allocationId"].(string))
					for _, record := range allocation["records"].([]any) {
						see(record.(map[string]any), allocation["sourceEvidence"].([]any)[0].(map[string]any))
					}
				}
				if page == 0 {
					for _, item := range got["directEvidence"].([]any) {
						directs++
						direct := item.(map[string]any)
						see(direct["tradingRecord"].(map[string]any), direct["sourceEvidence"].(map[string]any))
					}
				}
			}
		}
		for name, ids := range listed[unit] {
			if got := idSet(seen[name]); !reflect.DeepEqual(got, ids) {
				t.Fatal(unit, name, got, "want", ids)
			}
		}
	}
	if allocations == 0 || directs == 0 {
		t.Fatal("the result has too little evidence to compare", allocations, directs)
	}
	s.exact(t, evidenceOf(s.unitsOf(t, runID)[0], ""), id)
}

func evidenceRig(t *testing.T) (analysisHTTP, int64) {
	t.Helper()
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	s.showable(t, run.ID)

	return s, run.ID
}

func TestAnalysisUnitEvidencePagesAndOrder(t *testing.T) {
	s, runID := evidenceRig(t)
	id := strconv.FormatInt(runID, 10)
	want, items := s.expectedEvidence(t, runID, "unit-10")
	reason := "ONGOING_EPISODE"
	want["memberships"] = []any{
		map[string]any{"metricId": metricReentry, "role": "SUBJECT", "exclusionReason": nil},
		map[string]any{"metricId": metricHolding, "role": "EXCLUDED", "exclusionReason": reason},
	}
	if len(want["directEvidence"].([]any)) != 1 || len(items) != 23 {
		t.Fatal("fixture", len(items))
	}
	for query, c := range map[string]struct{ page, size, first, last int }{
		"": {0, 20, 0, 20}, "?page=1": {1, 20, 20, 23}, "?size=100": {0, 100, 0, 23}, "?size=22": {0, 22, 0, 22},
		"?size=22&page=1": {1, 22, 22, 23}, "?page=22&size=1": {22, 1, 22, 23}, "?page=23&size=1": {23, 1, 0, 0},
		"?page=2147483647&size=100": {2147483647, 100, 0, 0},
	} {
		want["page"], want["size"] = json.Number(strconv.Itoa(c.page)), json.Number(strconv.Itoa(c.size))
		want["items"] = items[c.first:c.last]
		if got := s.exact(t, evidenceOf("unit-10", query), id); !reflect.DeepEqual(got, want) {
			gotText, _ := json.Marshal(got)
			t.Fatalf("%s = %.3000s", query, gotText)
		}
	}

	// The expectation above is computed. These are the values of the fixture.
	last := items[22].(map[string]any)
	if last["allocationId"] != "unit-10:\uff5e" || items[21].(map[string]any)["allocationId"] != "unit-10:\U0001f600" {
		t.Fatal("order", last["allocationId"])
	}
	second := items[1].(map[string]any)
	var rows, types []any
	for _, row := range second["sourceEvidence"].([]any) {
		rows = append(rows, row.(map[string]any)["id"])
	}
	for _, record := range second["records"].([]any) {
		types = append(types, record.(map[string]any)["recordType"])
	}
	if !reflect.DeepEqual(rows, []any{"unit-10:000001:row-1", "unit-10:000001:row-2", "unit-10:000001:row-3"}) ||
		!reflect.DeepEqual(types, []any{"EXECUTION", "FEE", "VENUE_REPORTED_PNL"}) ||
		len(items[0].(map[string]any)["sourceEvidence"].([]any)) != 1 {
		t.Fatal(rows, types)
	}
	// The supplement has a PnL for it. The published allocation has none, and that is what is shown.
	if pnl, present := second["allocation"].(map[string]any)["allocatedReportedPnl"]; !present || pnl != nil {
		t.Fatal("PnL that was not published", pnl)
	}

	for _, unnamed := range []string{"unit-free", "unit-1", "UNIT-10", "unit\x00", "\xff"} {
		s.readResult(t, evidenceOf(unnamed, ""), id, 404, "RESOURCE_NOT_FOUND")
	}
	for _, malformed := range []string{"?size=101", "?size=0", "?page=-1", "?metricId=" + metricHolding} {
		s.readResult(t, evidenceOf("unit-10", malformed), id, 400, "REQUEST_INVALID")
		s.readResult(t, evidenceOf("unit-free", malformed), "1", 400, "REQUEST_INVALID")
	}
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+evidenceOf("unit-10", "").suffix,
		s.foreign(analysisEvidenceScope), ""), 404, "RESOURCE_NOT_FOUND")
}

// A unit whose only evidence is the summary of its position has no allocation to page through.
func TestAnalysisUnitEvidenceOfAUnitWithoutAllocations(t *testing.T) {
	s, runID := evidenceRig(t)
	s.storeEvidence(t, "unit-10", 0)
	for _, query := range []string{"", "?page=3&size=1"} {
		got := s.exact(t, evidenceOf("unit-10", query), strconv.FormatInt(runID, 10))
		direct := got["directEvidence"].([]any)
		if got["total"] != json.Number("0") || len(got["items"].([]any)) != 0 || len(direct) != 1 ||
			len(got["memberships"].([]any)) != 2 {
			t.Fatal(query, got)
		}
		record := direct[0].(map[string]any)["tradingRecord"].(map[string]any)
		row := direct[0].(map[string]any)["sourceEvidence"].(map[string]any)
		if record["recordType"] != "VENUE_POSITION_SUMMARY" || record["openedAt"] != "2026-01-02T10:00:01Z" ||
			record["price"] != nil || row["artifactRole"] != "POSITION_HISTORY" || row["maskedTradeId"] != nil {
			t.Fatal(record, row)
		}
	}
}

// Whether the original file is there is the state of now, and the same one the ImportSession shows.
func TestAnalysisUnitEvidenceShowsTheStateOfTheOriginalFile(t *testing.T) {
	s, runID := evidenceRig(t)
	for _, c := range []struct {
		name, change, availability string
		reparse                    bool
	}{
		{"kept", ``, "AVAILABLE", true},
		{"expired", `raw_expires_at=clock_timestamp()-interval '1 second',uploaded_at=clock_timestamp()-interval '1 day'`,
			"AVAILABLE", false},
		{"being deleted", `retention_status='DELETION_PENDING',raw_expires_at=clock_timestamp()+interval '1 day'`,
			"AVAILABLE", false},
		{"deletion failed", `retention_status='DELETION_FAILED'`, "AVAILABLE", false},
		{"without a key", `retention_status='ACTIVE',wrapped_dek=NULL`, "AVAILABLE", false},
		{"deleted", `retention_status='DELETED',deleted_at=clock_timestamp(),object_key=NULL,wrapped_dek=NULL,key_version=NULL`,
			"DELETED", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.change != "" {
				s.ddl(t, `UPDATE trading_source_artifacts SET `+c.change)
			}
			body := s.exact(t, evidenceOf("unit-10", "?size=2"), strconv.FormatInt(runID, 10))
			rows := []any{body["directEvidence"].([]any)[0].(map[string]any)["sourceEvidence"]}
			for _, item := range body["items"].([]any) {
				rows = append(rows, item.(map[string]any)["sourceEvidence"].([]any)...)
			}
			for _, item := range rows {
				row := item.(map[string]any)
				if row["rawAvailability"] != c.availability || row["rawReparseAvailable"] != c.reparse ||
					len(row["allowlistedFields"].([]any)) != 2 {
					t.Fatal(row)
				}
			}
			if len(rows) != 5 {
				t.Fatal("source rows", len(rows))
			}
		})
	}
}

// Evidence that is not stored is a fault of the page it belongs to, and nothing is left out for it.
func TestAnalysisUnitEvidenceIsWholeOrRefused(t *testing.T) {
	s, runID := evidenceRig(t)
	id := strconv.FormatInt(runID, 10)
	for _, table := range []string{"trading_records", "trading_ledger_analytics_supplement"} {
		s.ddl(t, `ALTER TABLE `+table+` DISABLE TRIGGER USER`)
	}
	s.ddl(t, `CREATE TABLE kept_members AS SELECT * FROM trading_ledger_revision_records;
CREATE TABLE kept_records AS SELECT * FROM trading_records;
CREATE TABLE kept_rows AS SELECT * FROM trading_source_evidence_snapshots;
CREATE TABLE kept_supplement AS SELECT * FROM trading_ledger_analytics_supplement`)
	const member = `DELETE FROM trading_ledger_revision_records WHERE record_id=`
	const setRecord, setInput = `UPDATE trading_records SET record_json=record_json||`,
		`UPDATE trading_ledger_analytics_supplement SET engine_input_json=`
	for _, c := range []struct {
		name, change string
		// second tells whether only the page of the changed allocation is refused.
		second bool
	}{
		{"record outside the Revision", member + `'unit-10:000001:fee'`, true},
		{"summary outside the Revision", member + `'unit-10:summary'`, false},
		{"record of another type", setRecord + `'{"recordType":"EXECUTION"}' WHERE record_id='unit-10:000001:fee'`, true},
		{"summary of another type", setRecord + `'{"recordType":"FEE"}' WHERE record_id='unit-10:summary'`, false},
		{"record under another ID", setRecord + `'{"recordId":"other"}' WHERE record_id='unit-10:000001:fee'`, true},
		{"row without its hash", `UPDATE trading_source_evidence_snapshots SET evidence_json=evidence_json-'sourceRowHash'
WHERE snapshot_id='unit-10:000001:row-1'`, true},
		{"row with a trade number", `UPDATE trading_source_evidence_snapshots
SET evidence_json=evidence_json||'{"maskedTradeId":"123456"}' WHERE snapshot_id='unit-10:000001:row-1'`, true},
		{"row of another file", `UPDATE trading_source_evidence_snapshots
SET evidence_json=evidence_json||'{"coreArtifactId":"1"}' WHERE snapshot_id='unit-10:000001:row-1'`, true},
		{"two records in an allocation", setInput + `engine_input_json#-'{allocationEvidence,1,evidenceRecordIds,1}'
WHERE review_unit_id='unit-10'`, false},
		{"allocation under another ID", setInput + `jsonb_set(engine_input_json,'{allocationEvidence,1,allocationId}','"x"')
WHERE review_unit_id='unit-10'`, true},
		{"two records outside the allocations", setInput + `jsonb_set(engine_input_json,'{evidenceRecordIds,0}','"x"')
WHERE review_unit_id='unit-10'`, false},
		{"two summaries", setRecord + `'{"recordType":"VENUE_POSITION_SUMMARY"}' WHERE record_id='unit-10:000001:fee'; ` +
			setInput + `engine_input_json#-'{allocationEvidence,1,evidenceRecordIds,0}' WHERE review_unit_id='unit-10'`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.ddl(t, c.change)
			s.readResult(t, evidenceOf("unit-10", "?size=1&page=1"), id, 500, "INTERNAL_ERROR")
			status, code := 500, "INTERNAL_ERROR"
			if c.second {
				status, code = 200, ""
			}
			s.readResult(t, evidenceOf("unit-10", "?size=1"), id, status, code)

			s.ddl(t, `DELETE FROM trading_ledger_analytics_supplement;
INSERT INTO trading_ledger_analytics_supplement SELECT * FROM kept_supplement;
UPDATE trading_records t SET record_json=k.record_json FROM kept_records k WHERE t.record_id=k.record_id;
UPDATE trading_source_evidence_snapshots t SET evidence_json=k.evidence_json FROM kept_rows k WHERE t.snapshot_id=k.snapshot_id;
INSERT INTO trading_ledger_revision_records SELECT * FROM kept_members ON CONFLICT DO NOTHING`)
			s.readResult(t, evidenceOf("unit-10", "?size=1&page=1"), id, 200, "")
		})
	}
}

// anotherOwner asks Record for the evidence of the Run's Revision as another owner.
type anotherOwner struct{ analysisreview.Reader }

func (r anotherOwner) UnitEvidence(ctx context.Context, ownerID int64, revisionID string, q analysisreview.EvidenceQuery) (
	analysisreview.UnitEvidence, error,
) {
	return r.Reader.UnitEvidence(ctx, ownerID+1, revisionID, q)
}

// These hold below the HTTP adapter and the judgement of the Run, which would refuse the same requests.
func TestAnalysisUnitEvidenceOfTheOwnerAndTheResult(t *testing.T) {
	s, runID := evidenceRig(t)
	bind := func(wrap func(analysisreview.Reader) analysisreview.Reader) func() (contract.EvidencePage, error) {
		queries, err := resultquery.New(resultquery.Options{
			Pool: s.pool, Snapshot: snapshotRunnerOf(t, s.pool),
			BindAccess: func(scope *database.Scope) record.Access { return recordaccess.Bind(s.pool, scope) },
			BindReview: func(scope *database.Scope) analysisreview.Reader { return wrap(recordreview.Bind(s.pool, scope)) },
		})
		if err != nil {
			t.Fatal(err)
		}

		return func() (contract.EvidencePage, error) {
			return queries.Evidence(s.ctx, contract.EvidenceQuery{
				OwnerID: owner, RunID: strconv.FormatInt(runID, 10), UnitID: "unit-10", Size: 20,
			})
		}
	}
	read := bind(func(r analysisreview.Reader) analysisreview.Reader { return r })
	if page, err := read(); err != nil || page.Total != 23 {
		t.Fatal(page.Total, err)
	}
	// The Revision of the Run exists for its owner, so one that Record does not find is a fault.
	foreign := bind(func(r analysisreview.Reader) analysisreview.Reader { return anotherOwner{r} })
	if _, err := foreign(); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("another owner", err)
	}

	s.exec(t, `DELETE FROM trading_analysis_result_memberships WHERE review_unit_id='unit-10'`)
	if _, err := read(); !errors.Is(err, contract.ErrIntegrity) {
		t.Fatal("a classified unit without a membership", err)
	}
}
