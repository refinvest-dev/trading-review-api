package ownerhttp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
)

func pair() resultquery.Pair {
	return resultquery.Pair{LossID: "loss", EntryID: "entry", Currency: "USDT",
		JSON: json.RawMessage(`{"lossId":"loss","ratio":{"denominator":"3","numerator":"1"}}`)}
}

func TestPairListReadsItsQuery(t *testing.T) {
	var got resultquery.PairsQuery
	o := options()
	o.ListPairs = func(_ context.Context, q resultquery.PairsQuery) (resultquery.PairPage, error) {
		got = q
		return resultquery.PairPage{RunID: 7, Page: q.Page, Size: q.Size}, nil
	}
	for query, want := range map[string]resultquery.PairsQuery{
		"": {Size: 20}, "?size=1&page=3": {Page: 3, Size: 1}, "?page=2147483647&size=100": {Page: 2147483647, Size: 100},
	} {
		want.OwnerID, want.RunID, want.MetricID = 3, "7", exposureMetric
		status, body := serve(t, o, request(http.MethodGet, pairsPath+query))
		items, listed := body["items"].([]any)
		if status != 200 || got != want || len(body) != 4 || !listed || len(items) != 0 || body["total"] != 0.0 {
			t.Fatal(query, status, body, got)
		}
	}
	// Which Metric has pairs is for the use case to say.
	if serve(t, o, request(http.MethodGet, getPath+"/metrics/"+holdingMetric+"/pairs")); got.MetricID != holdingMetric {
		t.Fatal(got)
	}

	o.ListPairs = func(context.Context, resultquery.PairsQuery) (resultquery.PairPage, error) {
		t.Error("a malformed request reached its use case")
		return resultquery.PairPage{}, nil
	}
	for _, path := range []string{
		pairsPath + "?", pairsPath + "?size=0", pairsPath + "?size=101", pairsPath + "?page=2147483648",
		pairsPath + "?metricId=" + exposureMetric, pairsPath + "?size=1&size=1",
		getPath + "/metrics/%49NITIAL_EXPOSURE_CHANGE_AFTER_LOSS/pairs",
	} {
		mustFail(t, o, request(http.MethodGet, path), 400, "REQUEST_INVALID", false)
	}
	for _, path := range []string{pairsPath + "/", pairsPath + "/1", getPath + "/metrics//pairs",
		getPath + "/a/metrics/" + exposureMetric + "/pairs", getPath + "/pairs"} {
		if status, body := serve(t, o, request(http.MethodGet, path)); status != 404 || body != nil {
			t.Fatal(path, status, body)
		}
	}
}

func TestPairPagesAreSentWholeOrNot(t *testing.T) {
	status, body := serve(t, options(), request(http.MethodGet, pairsPath))
	want := map[string]any{"page": 0.0, "size": 20.0, "total": 1.0, "items": []any{map[string]any{
		"lossId": "loss", "ratio": map[string]any{"denominator": "3", "numerator": "1"}}}}
	if status != 200 || !reflect.DeepEqual(body, want) {
		t.Fatal(status, body)
	}

	for name, change := range map[string]func(*resultquery.PairPage){
		"another Run":  func(p *resultquery.PairPage) { p.RunID = 8 },
		"another page": func(p *resultquery.PairPage) { p.Page = 1 },
		"another size": func(p *resultquery.PairPage) { p.Size = 21 },
		"a short page": func(p *resultquery.PairPage) { p.Total = 2 },
		"a long page":  func(p *resultquery.PairPage) { p.Total = 0 },
		"no loss":      func(p *resultquery.PairPage) { p.Items[0].LossID = "" },
		"no value":     func(p *resultquery.PairPage) { p.Items[0].JSON = nil },
	} {
		o := options()
		o.ListPairs = func(_ context.Context, q resultquery.PairsQuery) (resultquery.PairPage, error) {
			page := resultquery.PairPage{RunID: 7, Items: []resultquery.Pair{pair()}, Size: q.Size, Total: 1}
			change(&page)
			return page, nil
		}
		t.Run(name, func(t *testing.T) {
			mustFail(t, o, request(http.MethodGet, pairsPath), 500, "INTERNAL_ERROR", false)
		})
	}
}
