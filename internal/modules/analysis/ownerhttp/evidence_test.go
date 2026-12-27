package ownerhttp_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
)

func sourceRow(id string) resultquery.SourceRow {
	return resultquery.SourceRow{
		ID: id, ArtifactID: "11", ArtifactRole: "TRADE_HISTORY", Number: 2, Hash: strings.Repeat("a", 64),
		Dialect: "dialect", MaskingPolicyVersion: "SOURCE_EVIDENCE_MASK_V1", CapturedAt: "2026-01-02T10:00:01Z",
		RawReparseAvailable: true,
	}
}

func evidenceRecord(id, recordType string) resultquery.EvidenceRecord {
	return resultquery.EvidenceRecord{ID: id, Type: recordType, RowID: "row"}
}

// evidence is the page of a unit with one allocation and without any value the public schema lets be absent.
func evidence(q resultquery.EvidenceQuery) resultquery.EvidencePage {
	return resultquery.EvidencePage{
		RunID: 7, UnitID: q.UnitID, RevisionID: "revision", SchemaVersion: "SOURCE_EVIDENCE_V1",
		Memberships: []resultquery.UnitMembership{{MetricID: holdingMetric, Role: "SUBJECT"}},
		Items: []resultquery.AllocationEvidence{{
			ID: "allocation", ExecutionID: "execution", Action: "OPEN", Quantity: resultquery.Quantity{Value: "0"},
			Records: []resultquery.EvidenceRecord{evidenceRecord("execution", "EXECUTION"),
				evidenceRecord("fee", "FEE"), evidenceRecord("pnl", "VENUE_REPORTED_PNL")},
			Rows: []resultquery.SourceRow{sourceRow("row")},
		}},
		Page: q.Page, Size: q.Size, Total: 1,
	}
}

func TestEvidenceReadsItsQueryAndTheIDOfItsUnit(t *testing.T) {
	var got resultquery.EvidenceQuery
	o := options()
	o.GetUnitEvidence = func(_ context.Context, q resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
		got = q
		page := evidence(q)
		page.Items, page.Total = nil, 0
		return page, nil
	}
	for query, want := range map[string]resultquery.EvidenceQuery{
		"": {Size: 20}, "?size=1&page=3": {Page: 3, Size: 1}, "?page=2147483647&size=100": {Page: 2147483647, Size: 100},
	} {
		want.OwnerID, want.RunID, want.UnitID = 3, "7", "unit"
		status, body := serve(t, o, request(http.MethodGet, evidencePath+query))
		items, listed := body["items"].([]any)
		direct, present := body["directEvidence"].([]any)
		if status != 200 || got != want || len(body) != 10 || !listed || len(items) != 0 || !present ||
			len(direct) != 0 || body["total"] != 0.0 {
			t.Fatal(query, status, body, got)
		}
	}
	for _, id := range []string{"a:b", "a/evidence", "a%2Fb", "a b?c#d", "\U0001f600", "evidence", "\xff"} {
		status, _ := serve(t, o, request(http.MethodGet, unitsPath+"/"+url.PathEscape(id)+"/evidence"))
		if status != 200 || got.UnitID != id {
			t.Fatalf("%q = %d %+v", id, status, got)
		}
	}

	o.GetUnitEvidence = func(context.Context, resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
		t.Error("a malformed request reached its use case")
		return resultquery.EvidencePage{}, nil
	}
	for _, query := range []string{"?", "?size=0", "?size=101", "?page=2147483648", "?page=-1", "?page=01",
		"?size=1&size=1", "?metricId=" + holdingMetric, "?membershipRole=SUBJECT"} {
		mustFail(t, o, request(http.MethodGet, evidencePath+query), 400, "REQUEST_INVALID", false)
	}
	for _, path := range []string{evidencePath + "/", evidencePath + "/1", unitsPath + "//evidence", getPath + "/evidence",
		getPath + "/a/review-units/unit/evidence"} {
		if status, body := serve(t, o, request(http.MethodGet, path)); status != 404 || body != nil {
			t.Fatal(path, status, body)
		}
	}
	// "evidence" may be the ID of a unit, and the read of a unit does not open its evidence.
	if status, body := serve(t, o, request(http.MethodGet, unitsPath+"/evidence")); status != 200 || body["id"] != "evidence" {
		t.Fatal(status, body)
	}
	o.GetUnitEvidence = nil
	if status, body := serve(t, o, request(http.MethodGet, evidencePath)); status != 404 || body != nil {
		t.Fatal(status, body)
	}
}

func TestEvidenceKeepsWhatIsAbsentApartFromZero(t *testing.T) {
	source := map[string]any{
		"id": "row", "artifactId": "11", "artifactRole": "TRADE_HISTORY", "sourceRowNumber": 2.0,
		"sourceRowHash": strings.Repeat("a", 64), "dialect": "dialect", "evidenceKind": "RETAINED_SNAPSHOT",
		"rawAvailability": "AVAILABLE", "rawReparseAvailable": true, "maskingPolicyVersion": "SOURCE_EVIDENCE_MASK_V1",
		"maskedTradeId": nil, "maskedOrderId": nil, "allowlistedFields": []any{}, "capturedAt": "2026-01-02T10:00:01Z",
	}
	record := func(id, recordType string) map[string]any {
		return map[string]any{"recordId": id, "recordType": recordType, "occurredAt": nil, "openedAt": nil,
			"closedAt": nil, "price": nil, "sourceEvidenceSnapshotId": "row"}
	}
	allocation := map[string]any{"tradingRecordId": "execution", "action": "OPEN",
		"allocatedQuantity": map[string]any{"value": "0", "sourceScale": 0.0}, "allocatedFee": nil,
		"allocatedReportedPnl": nil}
	want := map[string]any{
		"analysisRunId": "7", "reviewUnitId": "unit", "ledgerRevisionId": "revision",
		"evidenceSchemaVersion": "SOURCE_EVIDENCE_V1", "page": 0.0, "size": 20.0, "total": 1.0,
		"memberships":    []any{map[string]any{"metricId": holdingMetric, "role": "SUBJECT", "exclusionReason": nil}},
		"directEvidence": []any{},
		"items": []any{map[string]any{"allocationId": "allocation", "allocation": allocation,
			"records":        []any{record("execution", "EXECUTION"), record("fee", "FEE"), record("pnl", "VENUE_REPORTED_PNL")},
			"sourceEvidence": []any{source}}},
	}
	if status, body := serve(t, options(), request(http.MethodGet, evidencePath)); status != 200 || !reflect.DeepEqual(body, want) {
		t.Fatal(status, body)
	}

	o := options()
	o.GetUnitEvidence = func(_ context.Context, q resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
		page := evidence(q)
		at, opened, closed, reason := "2026-01-02T10:00:01Z", "2026-01-02T10:00:02Z", "2026-01-02T10:00:03Z", "ONGOING_EPISODE"
		trade, order := "tra_1", "ord_1"
		page.Memberships[0].ExclusionReason = &reason
		item := &page.Items[0]
		item.Fee = &resultquery.Money{Amount: "0", Currency: "BNB", SourceScale: 8}
		item.ReportedPnl = &resultquery.Money{Amount: "-1.5", Currency: "USDT", SourceScale: 1}
		item.Records[0].OccurredAt, item.Records[0].Price = &at, &resultquery.Quantity{Value: "1.10", SourceScale: 2}
		row := &item.Rows[0]
		row.MaskedTradeID, row.MaskedOrderID, row.RawReparseAvailable = &trade, &order, false
		row.Fields = []resultquery.SourceField{{Name: "Price", Value: ""}}
		summary := evidenceRecord("summary", "VENUE_POSITION_SUMMARY")
		summary.OpenedAt, summary.ClosedAt = &opened, &closed
		page.Direct = &resultquery.DirectEvidence{Record: summary, Row: sourceRow("row")}
		page.Direct.Row.RawDeleted, page.Direct.Row.RawReparseAvailable = true, false
		return page, nil
	}
	want["memberships"].([]any)[0].(map[string]any)["exclusionReason"] = "ONGOING_EPISODE"
	allocation["allocatedFee"] = map[string]any{"amount": "0", "currency": "BNB", "sourceScale": 8.0}
	allocation["allocatedReportedPnl"] = map[string]any{"amount": "-1.5", "currency": "USDT", "sourceScale": 1.0}
	execution := want["items"].([]any)[0].(map[string]any)["records"].([]any)[0].(map[string]any)
	execution["occurredAt"], execution["price"] = "2026-01-02T10:00:01Z", map[string]any{"value": "1.10", "sourceScale": 2.0}
	summary := record("summary", "VENUE_POSITION_SUMMARY")
	summary["openedAt"], summary["closedAt"] = "2026-01-02T10:00:02Z", "2026-01-02T10:00:03Z"
	deleted := map[string]any{}
	for name, value := range source {
		deleted[name] = value
	}
	deleted["rawAvailability"], deleted["rawReparseAvailable"] = "DELETED", false
	want["directEvidence"] = []any{map[string]any{"tradingRecord": summary, "sourceEvidence": deleted}}
	source["maskedTradeId"], source["maskedOrderId"], source["rawReparseAvailable"] = "tra_1", "ord_1", false
	source["allowlistedFields"] = []any{map[string]any{"name": "Price", "value": ""}}
	if status, body := serve(t, o, request(http.MethodGet, evidencePath)); status != 200 || !reflect.DeepEqual(body, want) {
		t.Fatal(status, body)
	}
}

func TestEvidencePagesAreSentWholeOrNot(t *testing.T) {
	for name, change := range map[string]func(*resultquery.EvidencePage){
		"another Run":   func(p *resultquery.EvidencePage) { p.RunID = 8 },
		"another unit":  func(p *resultquery.EvidencePage) { p.UnitID = "other" },
		"another page":  func(p *resultquery.EvidencePage) { p.Page = 1 },
		"another size":  func(p *resultquery.EvidencePage) { p.Size = 21 },
		"a short page":  func(p *resultquery.EvidencePage) { p.Total = 2 },
		"a long page":   func(p *resultquery.EvidencePage) { p.Total = 0 },
		"no Revision":   func(p *resultquery.EvidencePage) { p.RevisionID = "" },
		"no version":    func(p *resultquery.EvidencePage) { p.SchemaVersion = "" },
		"no membership": func(p *resultquery.EvidencePage) { p.Memberships = nil },
		"two records":   func(p *resultquery.EvidencePage) { p.Items[0].Records = p.Items[0].Records[:2] },
		"no source row": func(p *resultquery.EvidencePage) { p.Items[0].Rows = nil },
		"too many rows": func(p *resultquery.EvidencePage) {
			row := p.Items[0].Rows[0]
			p.Items[0].Rows = []resultquery.SourceRow{row, row, row, row}
		},
	} {
		o := options()
		o.GetUnitEvidence = func(_ context.Context, q resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
			page := evidence(q)
			change(&page)
			return page, nil
		}
		t.Run(name, func(t *testing.T) {
			mustFail(t, o, request(http.MethodGet, evidencePath), 500, "INTERNAL_ERROR", false)
		})
	}
}
