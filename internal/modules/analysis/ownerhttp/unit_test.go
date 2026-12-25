package ownerhttp_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
)

// unit is one without any value the public schema lets be absent.
func unit(id string) resultquery.Unit {
	return resultquery.Unit{
		RunID: 7, ID: id, Type: "FUTURES_POSITION_EPISODE", InstrumentID: "instrument", Direction: "LONG",
		OutcomeClassification: "UNAVAILABLE", ReconstructionStatus: "RIGHT_CENSORED",
		ReconciliationStatus: "INCOMPLETE_TRADES", Capability: []string{}, ExclusionReasons: []string{},
	}
}

func TestUnitListReadsItsQuery(t *testing.T) {
	const holding, role = holdingMetric, "PRIOR_BASELINE"
	var got resultquery.UnitsQuery
	o := options()
	o.ListUnits = func(_ context.Context, q resultquery.UnitsQuery) (resultquery.UnitPage, error) {
		got = q
		return resultquery.UnitPage{RunID: 7, Page: q.Page, Size: q.Size}, nil
	}
	for query, want := range map[string]resultquery.UnitsQuery{
		"":                          {Size: 20},
		"?page=2147483647&size=100": {Page: 2147483647, Size: 100},
		"?metricId=" + holding:      {MetricID: holding, Size: 20},
		"?membershipRole=" + role:   {Role: role, Size: 20},
		"?membershipRole=" + role + "&size=1&metricId=" + holding + "&page=3": {MetricID: holding, Role: role, Page: 3, Size: 1},
	} {
		want.OwnerID, want.RunID = 3, "7"
		status, body := serve(t, o, request(http.MethodGet, unitsPath+query))
		items, listed := body["items"].([]any)
		if status != 200 || got != want || len(body) != 4 || !listed || len(items) != 0 || body["total"] != 0.0 {
			t.Fatal(query, status, body, got)
		}
	}

	o.ListUnits = func(context.Context, resultquery.UnitsQuery) (resultquery.UnitPage, error) {
		t.Error("a malformed query reached its use case")
		return resultquery.UnitPage{}, nil
	}
	for _, query := range []string{
		"?", "?size=0", "?size=101", "?page=-1", "?page=2147483648", "?page=01", "?page=", "?metricId", "?metricId=",
		"?membershipRole=", "?role=" + role, "?metricid=" + holding, "?metricId=" + holding + "&metricId=" + holding,
		"?size=1&size=1", "?size=1&", "?metricId=%zz",
	} {
		mustFail(t, o, request(http.MethodGet, unitsPath+query), 400, "REQUEST_INVALID", false)
	}
}

// A unit ID is an opaque text, so its segment may be escaped. The rest of the path may not.
func TestUnitReadTakesAnyIDOfAList(t *testing.T) {
	for _, id := range []string{"episode_1", "a:b", "a/b", "a%2Fb", "a b?c#d", "\U0001f600", "a/review", "\xff"} {
		o := options()
		o.GetUnit = func(_ context.Context, q resultquery.UnitQuery) (resultquery.Unit, error) {
			if q != (resultquery.UnitQuery{OwnerID: 3, RunID: "7", UnitID: id}) {
				t.Errorf("%q: %+v", id, q)
			}
			return unit(id), nil
		}
		status, body := serve(t, o, request(http.MethodGet, unitsPath+"/"+url.PathEscape(id)))
		if status != 200 || body["analysisRunId"] != "7" || id != "\xff" && body["id"] != id {
			t.Fatalf("%q = %d %v", id, status, body)
		}
	}

	for _, path := range []string{unitPath + "?", unitPath + "?page=0"} {
		mustFail(t, options(), request(http.MethodGet, path), 400, "REQUEST_INVALID", false)
	}
	for _, path := range []string{unitsPath + "/", unitPath + "/", unitPath + "/evidence", getPath + "/a/review-units",
		getPath + "/a/review-units/unit"} {
		if status, body := serve(t, options(), request(http.MethodGet, path)); status != 404 || body != nil {
			t.Fatal(path, status, body)
		}
	}
}

func TestUnitsKeepWhatIsAbsentApartFromZero(t *testing.T) {
	status, bare := serve(t, options(), request(http.MethodGet, unitPath))
	want := map[string]any{
		"id": "unit", "analysisRunId": "7", "type": "FUTURES_POSITION_EPISODE", "instrumentIds": []any{"instrument"},
		"direction": "LONG", "openedAt": nil, "closedAt": nil, "initialQuantity": nil, "initialNotional": nil,
		"outcome":              map[string]any{"classification": "UNAVAILABLE", "netTradingPnl": nil, "fundingTreatment": "EXCLUDED"},
		"reconstructionStatus": "RIGHT_CENSORED", "reconciliationStatus": "INCOMPLETE_TRADES",
		"capability": []any{}, "dataQuality": []any{},
	}
	if status != 200 || !reflect.DeepEqual(bare, want) {
		t.Fatal(status, bare)
	}

	o := options()
	o.GetUnit = func(context.Context, resultquery.UnitQuery) (resultquery.Unit, error) {
		stored := unit("unit")
		opened := "2026-01-02T10:00:01Z"
		stored.OpenedAt = &opened
		stored.InitialQuantity = &resultquery.Quantity{Value: "0"}
		stored.InitialNotional = &resultquery.Money{Amount: "123456789012345678901234567890.1", Currency: "USDT", SourceScale: 1}
		stored.NetTradingPnl = &resultquery.Money{Amount: "0", Currency: "USDT", SourceScale: 2}
		stored.ExclusionReasons = []string{"EPISODE_RIGHT_CENSORED"}
		return stored, nil
	}
	want["openedAt"] = "2026-01-02T10:00:01Z"
	want["initialQuantity"] = map[string]any{"value": "0", "sourceScale": 0.0}
	want["initialNotional"] = map[string]any{
		"amount": "123456789012345678901234567890.1", "currency": "USDT", "sourceScale": 1.0}
	want["outcome"].(map[string]any)["netTradingPnl"] = map[string]any{"amount": "0", "currency": "USDT", "sourceScale": 2.0}
	want["dataQuality"] = []any{"EPISODE_RIGHT_CENSORED"}
	if status, body := serve(t, o, request(http.MethodGet, unitPath)); status != 200 || !reflect.DeepEqual(body, want) {
		t.Fatal(status, body)
	}
}

func TestUnitsOutsideThePublicSchemaAreNotSent(t *testing.T) {
	for name, change := range map[string]func(*resultquery.Unit){
		"another Run":       func(u *resultquery.Unit) { u.RunID = 8 },
		"no ID":             func(u *resultquery.Unit) { u.ID = "" },
		"no instrument":     func(u *resultquery.Unit) { u.InstrumentID = "" },
		"no classification": func(u *resultquery.Unit) { u.OutcomeClassification = "" },
		"no capability":     func(u *resultquery.Unit) { u.Capability = nil },
		"no reasons":        func(u *resultquery.Unit) { u.ExclusionReasons = nil },
	} {
		t.Run(name, func(t *testing.T) {
			stored := unit("unit")
			change(&stored)
			o := options()
			o.GetUnit = func(context.Context, resultquery.UnitQuery) (resultquery.Unit, error) { return stored, nil }
			o.ListUnits = func(_ context.Context, q resultquery.UnitsQuery) (resultquery.UnitPage, error) {
				return resultquery.UnitPage{RunID: 7, Items: []resultquery.Unit{stored}, Size: q.Size, Total: 1}, nil
			}
			mustFail(t, o, request(http.MethodGet, unitPath), 500, "INTERNAL_ERROR", false)
			mustFail(t, o, request(http.MethodGet, unitsPath), 500, "INTERNAL_ERROR", false)
		})
	}

	o := options()
	o.GetUnit = func(context.Context, resultquery.UnitQuery) (resultquery.Unit, error) { return unit("other"), nil }
	mustFail(t, o, request(http.MethodGet, unitPath), 500, "INTERNAL_ERROR", false)
	for name, change := range map[string]func(*resultquery.UnitPage){
		"another Run":  func(p *resultquery.UnitPage) { p.RunID = 8 },
		"another page": func(p *resultquery.UnitPage) { p.Page = 1 },
		"another size": func(p *resultquery.UnitPage) { p.Size = 21 },
		"a short page": func(p *resultquery.UnitPage) { p.Total = 2 },
		"a long page":  func(p *resultquery.UnitPage) { p.Total = 0 },
	} {
		o.ListUnits = func(_ context.Context, q resultquery.UnitsQuery) (resultquery.UnitPage, error) {
			page := resultquery.UnitPage{RunID: 7, Items: []resultquery.Unit{unit("unit")}, Size: q.Size, Total: 1}
			change(&page)
			return page, nil
		}
		t.Run(name, func(t *testing.T) {
			mustFail(t, o, request(http.MethodGet, unitsPath), 500, "INTERNAL_ERROR", false)
		})
	}
}
