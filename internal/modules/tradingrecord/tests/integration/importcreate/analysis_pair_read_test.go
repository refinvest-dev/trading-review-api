package importcreate_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// The pairs of the exposure Metric (ADR-107, TR-ACC-ANALYSIS-053), over TLS on the production composition. The tests
// of the other result reads also cover this one.

const analysisPairsScope = "trading-review:analysis:metric-pairs:list"

func pairList(query string) resultRead {
	return resultRead{"pairs", analysisPairsScope, "/metrics/" + metricExposure + "/pairs" + query}
}

// pairText is a stored pair, whose numbers no float keeps.
func pairText(n int) string {
	return fmt.Sprintf(`{"absoluteDelta":"-123456789012345678901234567890.%04d","baselineDelta":null,`+
		`"baselineEpisodeCount":9007199254740991,"baselineMedian":{"denominator":"3","numerator":"%d"},`+
		`"baselineRatio":null,"baselineReason":"ZERO_DENOMINATOR","currency":"USDT","entryId":"entry-%04d",`+
		`"entryNotional":"1.10","lossId":"loss-%04d","lossNotional":"0","percentageDelta":{"denominator":"7",`+
		`"numerator":"-123456789012345678901234567890"},"ratio":{"denominator":"1","numerator":"0"},`+
		`"sameDirection":false,"sameInstrument":true}`, n, n, n, n)
}

// storePairs writes the last pair first, so that only their places order them.
func (a analysisRig) storePairs(t *testing.T, runID int64, count int) {
	t.Helper()
	for n := count - 1; n >= 0; n-- {
		a.exec(t, `INSERT INTO trading_analysis_result_pairs (run_id,ordinal,pair_json) VALUES ($1,$2,$3)`,
			runID, n, pairText(n))
	}
}

// receivedPairs are the pairs of the received payload as the list shows them.
func (s analysisHTTP) receivedPairs(t *testing.T, runID int64) []any {
	t.Helper()
	want := []any{}
	for _, item := range s.payload(t, runID)["metrics"].([]any) {
		if metric := item.(map[string]any); metric["metricId"] == metricExposure {
			for _, pair := range metric["values"].(map[string]any)["pairs"].([]any) {
				public := maps(pair.(map[string]any))
				delete(public, "baselineGroupId")
				want = append(want, public)
			}
		}
	}

	return want
}

// mustListEveryPair compares all pages with the received payload, whatever the number of pairs.
func (s analysisHTTP) mustListEveryPair(t *testing.T, runID int64) int {
	t.Helper()
	want := s.receivedPairs(t, runID)
	total := json.Number(strconv.Itoa(len(want)))
	got := []any{}
	for page := 0; page == 0 || page*100 < len(want); page++ {
		body := s.exact(t, pairList(fmt.Sprintf("?size=100&page=%d", page)), strconv.FormatInt(runID, 10))
		if body["total"] != total {
			t.Fatal("total of the pairs", body["total"], "want", total)
		}
		got = append(got, body["items"].([]any)...)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("the pages differ from the pairs of the payload", len(got), len(want))
	}

	return len(want)
}

// mustShowPairs compares the pages of one and of all pairs with the received payload.
func (s analysisHTTP) mustShowPairs(t *testing.T, runID int64) {
	t.Helper()
	id := strconv.FormatInt(runID, 10)
	want := s.receivedPairs(t, runID)
	if len(want) != 2 {
		t.Fatal("the result has other pairs", len(want))
	}

	total := json.Number(strconv.Itoa(len(want)))
	metric := exactObject(t, s.shown(t, resultRead{metricExposure, analysisMetricScope, "/metrics/" + metricExposure}, id))
	if count := metric["values"].(map[string]any)["pairCount"]; count != total {
		t.Fatal("pairCount", count, "want", total)
	}
	if got := s.exact(t, pairList(""), id); !reflect.DeepEqual(got, map[string]any{
		"items": want, "page": json.Number("0"), "size": json.Number("20"), "total": total,
	}) {
		t.Fatalf("pairs = %v\nwant %v", got, want)
	}
	for n := range want {
		got := s.exact(t, pairList(fmt.Sprintf("?size=1&page=%d", n)), id)
		if got["total"] != total || !reflect.DeepEqual(got["items"], want[n:n+1]) {
			t.Fatalf("pair %d = %v\nwant %v", n, got, want[n])
		}
	}
}

func TestAnalysisPairReadPagesAndKeepsEveryValue(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	// The Metric of these pairs is MISSING_CAPABILITY, and they are shown all the same.
	s.showable(t, run.ID)
	id := strconv.FormatInt(run.ID, 10)

	for query, want := range map[string][2]int{
		"": {0, 20}, "?page=1": {20, 23}, "?page=2": {}, "?size=100": {0, 23}, "?size=1&page=22": {22, 23},
		"?page=3&size=6": {18, 23}, "?page=1&size=23": {}, "?page=2147483647&size=100": {},
	} {
		body := s.exact(t, pairList(query), id)
		items := []any{}
		for n := want[0]; n < want[1]; n++ {
			items = append(items, any(exactObject(t, []byte(pairText(n)))))
		}
		if len(body) != 4 || body["total"] != json.Number("23") || !reflect.DeepEqual(body["items"], items) {
			t.Fatalf("%s = %v", query, body)
		}
	}
	for _, malformed := range []string{"?size=101", "?size=0", "?page=-1", "?page=2147483648", "?metricId=" + metricExposure} {
		for _, run := range []string{id, "1"} {
			s.readResult(t, pairList(malformed), run, 400, "REQUEST_INVALID")
		}
	}
	// The other Metrics have no pairs, whatever the Run.
	for _, metric := range []string{metricReentry, metricHolding} {
		s.readResult(t, resultRead{metric, analysisPairsScope, "/metrics/" + metric + "/pairs"}, id, 400, "REQUEST_INVALID")
	}
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+pairList("").suffix, s.foreign(analysisPairsScope), ""),
		404, "RESOURCE_NOT_FOUND")

	// A gap is noticed on the pages before and after it too, and not only on the one that would be short.
	s.exec(t, `UPDATE trading_analysis_result_pairs SET ordinal=23 WHERE ordinal=7`)
	for _, query := range []string{"?size=5", "?size=1&page=22", "?page=9"} {
		s.readResult(t, pairList(query), id, 500, "INTERNAL_ERROR")
	}

	// A result without pairs has an empty list, and not a missing one.
	s.exec(t, `DELETE FROM trading_analysis_result_pairs`)
	s.exec(t, `UPDATE trading_analysis_result_metrics SET projection_json=replace(projection_json,'"pairCount":23',
'"pairCount":0') WHERE metric_id=$1`, metricExposure)
	if body := s.exact(t, pairList(""), id); body["total"] != json.Number("0") || len(body["items"].([]any)) != 0 {
		t.Fatal("no pairs", body)
	}
}

// TestAnalysisPairReadMeasurement is ARQ-A08 for the pairs. Every value is about as long as Compute makes it. It is
// skipped unless:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS=5000,50000   (pairs of one result)
func TestAnalysisPairReadMeasurement(t *testing.T) {
	text := os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS")
	if text == "" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS=5000,50000 for the local measurement of the pairs")
	}
	for _, part := range strings.Split(text, ",") {
		pairs, err := strconv.Atoi(part)
		if err != nil || pairs < 100 {
			t.Fatal("TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS takes counts of at least 100, got", part)
		}
		t.Run(part, func(t *testing.T) {
			s := newAnalysisRig(t).serve(t)
			s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
			run := s.mustAdmit(t, s.command("key"))
			s.showable(t, run.ID)
			s.exec(t, `DELETE FROM trading_analysis_result_pairs`)
			s.exec(t, `UPDATE trading_analysis_result_metrics SET projection_json=replace(projection_json,'"pairCount":23',
'"pairCount":'||$2::text) WHERE metric_id=$1`, metricExposure, strconv.Itoa(pairs))
			s.exec(t, `INSERT INTO trading_analysis_result_pairs (run_id,ordinal,pair_json)
SELECT $1,n,'{"absoluteDelta":"-1234567890.1234567890123456","baselineDelta":'||q||',"baselineEpisodeCount":'||n||
',"baselineMedian":'||q||',"baselineRatio":'||q||',"baselineReason":null,"currency":"USDT","entryId":"episode_'||
lpad(to_hex(n+1),64,'0')||'","entryNotional":"1234567890.1234567890123456","lossId":"episode_'||lpad(to_hex(n),64,'0')||
'","lossNotional":"1234567890.1234567890123456","percentageDelta":'||q||',"ratio":'||q||
',"sameDirection":true,"sameInstrument":false}' FROM generate_series(0,$2::int-1) n,
(SELECT '{"denominator":"12345678901234567890123456","numerator":"-12345678901234567890123456"}' AS q) r`, run.ID, pairs)
			s.ddl(t, `ANALYZE`)

			s.measureReads(t, run.ID, pairList("?size=100"), pairList(fmt.Sprintf("?size=100&page=%d", pairs/100-1)))
		})
	}
}
