package importcreate_test

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ARQ-A08: the exposure Metric names every earlier unit of the same instrument and direction for every pair, so it
// grows with the square of the units, and the generated Revisions of the other measurement hold hardly any pair.
// This stores such a Metric as SQL, half of the units a loss and half its next entry. It is skipped unless:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS=500,1000,2000   (units of one instrument and direction)
func TestAnalysisPairReadMeasurement(t *testing.T) {
	text := os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS")
	if text == "" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_PAIRS=500,1000,2000 for the local measurement of the pairs")
	}
	for _, part := range strings.Split(text, ",") {
		units, err := strconv.Atoi(part)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(part, func(t *testing.T) {
			s := newAnalysisRig(t).serve(t)
			s.installMigrations(t, "analysis/0012_result_storage.sql")
			run := s.mustAdmit(t, s.command("key"))
			s.showable(t, run.ID)
			values := pairValues(units)
			s.exec(t, `UPDATE trading_analysis_result_metrics SET projection_json=$1 WHERE metric_id=$2`,
				projectionOf(metricExposure, "AVAILABLE", "ELIGIBLE", fmt.Sprintf("%d,%d,0", units, units/2), values),
				metricExposure)
			t.Logf("PAIRS units=%d pairs=%d valuesBytes=%d", units, units/2, len(values))
			s.measureReads(t, run.ID, resultReads()...)
		})
	}
}

// ARQ-A08 of the unit reads: a page is bounded by its size, and what may grow is the set it is taken from and the
// allocations the Revision keeps with a unit. Every unit has the longest lists the result contract names, and a
// membership of six Metrics and roles. It is skipped unless:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_UNITS=4700x2,20000x1,137x100   (units x allocations of each)
func TestAnalysisUnitReadMeasurement(t *testing.T) {
	text := os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_UNITS")
	if text == "" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_UNITS=4700x2,20000x1,137x100 for the local measurement of the units")
	}
	for _, part := range strings.Split(text, ",") {
		first, second, _ := strings.Cut(part, "x")
		units, unitsErr := strconv.Atoi(first)
		allocations, allocationsErr := strconv.Atoi(second)
		if unitsErr != nil || allocationsErr != nil || units < 100 {
			t.Fatal("TRADING_REVIEW_MEASURE_ANALYSIS_UNITS takes <units of at least 100>x<allocations>, got", part)
		}
		t.Run(part, func(t *testing.T) {
			s := newAnalysisRig(t).serve(t)
			s.installMigrations(t, "analysis/0012_result_storage.sql")
			run := s.mustAdmit(t, s.command("key"))
			s.showable(t, run.ID)
			s.manyUnits(t, run.ID, units, allocations)

			last := fmt.Sprintf("?size=100&page=%d", units/100-1)
			s.measureReads(t, run.ID, unitList("?size=100"), unitList(last), unitList("?size=100&metricId="+metricHolding),
				unitList(last+"&membershipRole=COMPARISON"),
				unitList("?size=100&membershipRole=COMPARISON&metricId="+metricReentry),
				oneUnit(fmt.Sprintf("episode_%064x", 1)))
		})
	}
}

func (a analysisRig) manyUnits(t *testing.T, runID int64, units, allocations int) {
	t.Helper()
	const id = `'episode_'||lpad(to_hex(n),64,'0')`
	a.exec(t, `INSERT INTO trading_ledger_review_units (revision_id,review_unit_id,unit_json)
SELECT $1::uuid,`+id+`,jsonb_build_object('reviewUnitId',`+id+`,'type','FUTURES_POSITION_EPISODE',
'instrumentId','instrument_'||repeat('a',64),'direction','SHORT','outcomeClassification','BREAKEVEN',
'reconstructionStatus','COMPLETE','reconciliationStatus','EXACT','openedAt','2026-01-02T10:00:01.123456Z',
'closedAt','2026-01-02T10:00:01.123456Z','initialQuantity','{"value":"1234567890.12345678","sourceScale":8}'::jsonb,
'initialNotional','{"amount":"1234567890.12345678","currency":"USDT","sourceScale":8}'::jsonb,
'netTradingPnl','{"amount":"-1234567890.12345678","currency":"USDT","sourceScale":8}'::jsonb,
'capability','["CLOSED_OUTCOME","EXECUTION_ORIGIN_KNOWN","FEES","FUNDING_PAYMENTS","INITIAL_EXPOSURE",
"MARKET_PRICE_PATH","MAX_EXPOSURE","POSITION_INCREASES","POSITION_MODE_OBSERVED_COMPATIBLE",
"POSITION_MODE_USER_DECLARED","STABLE_EPISODE_TIME","VENUE_POSITION_SUMMARY","VENUE_REPORTED_PNL"]'::jsonb,
'exclusionReasons','["EPISODE_LEFT_CENSORED","EPISODE_RIGHT_CENSORED","ONGOING_EPISODE"]'::jsonb,'allocations',(
SELECT jsonb_agg(jsonb_build_object('allocationId',md5(n||':'||k)||md5(k||':'||n),'recordId',md5(k||'-'||n)||md5(n||'-'||k),
'action','INCREASE','allocatedQuantity','{"value":"1","sourceScale":0}'::jsonb,'allocatedFee',
'{"amount":"0.1","currency":"USDT","sourceScale":2}'::jsonb)) FROM generate_series(1,$3::int) k))
FROM generate_series(1,$2::int) n`, a.revision, units, allocations)

	// The key of an ASCII ID is each byte after a zero byte. Only its order matters here.
	a.exec(t, `INSERT INTO trading_analysis_result_units (run_id,review_unit_id,sort_key,classified)
SELECT $1,`+id+`,convert_to(`+id+`,'UTF8'),true FROM generate_series(1,$2::int) n`, runID, units)
	a.exec(t, `INSERT INTO trading_analysis_result_memberships
(run_id,membership_id,sort_key,metric_id,role,review_unit_id)
SELECT $1,m||':'||n||':'||r,convert_to(m||':'||n||':'||r,'UTF8'),m,r,`+id+`
FROM generate_series(1,$2::int) n,unnest($3::text[]) m,unnest(ARRAY['SUBJECT','COMPARISON']) r`,
		runID, units, resultMetrics)
	a.ddl(t, `ANALYZE`)
}

func pairValues(units int) string {
	id := func(i int) string { return fmt.Sprintf(`"episode_%064x"`, i) }
	var earlier, pairs strings.Builder
	for i := 0; i+1 < units; i += 2 {
		if i > 0 {
			pairs.WriteByte(',')
		}
		pairs.WriteString(`{"absoluteDelta":"1","baselineDelta":null,"baselineEpisodeIds":[` + earlier.String() +
			`],"baselineMedian":null,"baselineRatio":null,"baselineReason":"INSUFFICIENT_PRIOR_BASELINE",` +
			`"currency":"USDT","entryId":` + id(i+1) + `,"entryNotional":"101","lossId":` + id(i) +
			`,"lossNotional":"100","percentageDelta":{"denominator":"100","numerator":"1"},` +
			`"ratio":{"denominator":"100","numerator":"101"},"sameDirection":true,"sameInstrument":true}`)
		if i > 0 {
			earlier.WriteByte(',')
		}
		earlier.WriteString(id(i) + "," + id(i+1))
	}
	count := strconv.Itoa(units / 2)

	return `{"absoluteDeltaByCurrency":[],"decreasedCount":0,"equalCount":0,"increasedCount":` + count +
		`,"medianNextEntryVsLossEpisodeRatio":null,"pairCount":` + count + `,"pairs":[` + pairs.String() +
		`],"percentageDeltaDistribution":null,"ratioDistribution":null}`
}

// countingWriter takes a response without keeping it, so that only what the handler holds is measured.
type countingWriter struct {
	header        http.Header
	status, bytes int
}

func (w *countingWriter) Header() http.Header    { return w.header }
func (w *countingWriter) WriteHeader(status int) { w.status = status }
func (w *countingWriter) Write(p []byte) (int, error) {
	w.bytes += len(p)
	return len(p), nil
}

// measureReads is ARQ-A08: the bytes, time and heap of reads of a published result. A time includes the
// authority check over TLS and every query, and not the transfer of the response. The heap is of the whole test
// process above what it held before the request.
func (s analysisHTTP) measureReads(t *testing.T, runID int64, reads ...resultRead) {
	t.Helper()
	const rounds = 5
	id := strconv.FormatInt(runID, 10)
	for _, read := range reads {
		var times []time.Duration
		var bytes int
		var allocated, peak uint64
		for range rounds {
			r := s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.token(read.scope), "")
			r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13}
			w := &countingWriter{header: http.Header{}}
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			stop, highest := make(chan struct{}), make(chan uint64)
			go func() {
				var most uint64
				for {
					var now runtime.MemStats
					runtime.ReadMemStats(&now)
					most = max(most, now.HeapAlloc)
					select {
					case <-stop:
						highest <- most
						return
					case <-time.After(time.Millisecond):
					}
				}
			}()
			started := time.Now()
			s.server.Config.Handler.ServeHTTP(w, r)
			times = append(times, time.Since(started))
			close(stop)
			most := <-highest
			runtime.ReadMemStats(&after)
			if w.status != http.StatusOK || bytes != 0 && w.bytes != bytes {
				t.Fatal(read.name, w.status, w.bytes, bytes)
			}
			bytes = w.bytes
			allocated = max(allocated, after.TotalAlloc-before.TotalAlloc)
			peak = max(peak, most-min(most, before.HeapAlloc))
		}
		slices.Sort(times)
		t.Logf("READ %s %s bytes=%d median=%v max=%v allocated=%d heapPeak=%d", read.name, read.suffix, bytes,
			times[rounds/2].Round(100*time.Microsecond), times[rounds-1].Round(100*time.Microsecond), allocated, peak)
	}
}
