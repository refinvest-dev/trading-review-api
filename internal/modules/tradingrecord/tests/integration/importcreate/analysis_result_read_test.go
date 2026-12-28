package importcreate_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	recordreview "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisreview"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Unit U13: the Review and Metric of a published result over TLS, on the production composition. The acceptance
// criteria are ARQ-A01 to ARQ-A04 and ARQ-A07 of the design.

const (
	analysisReviewScope = "trading-review:analysis:review:read"
	analysisMetricScope = "trading-review:analysis:metric:read"

	metricReentry  = "ENTRY_WITHIN_WINDOW_AFTER_LOSS"
	metricExposure = "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS"
	metricHolding  = "WIN_LOSS_HOLDING_DURATION_DIFFERENCE"
)

var resultMetrics = []string{metricReentry, metricExposure, metricHolding}

// resultRead is one of the operations that read a result.
type resultRead struct{ name, scope, suffix string }

func resultReads() []resultRead {
	reads := []resultRead{{"review", analysisReviewScope, "/review"}}
	for _, metric := range resultMetrics {
		reads = append(reads, resultRead{metric, analysisMetricScope, "/metrics/" + metric})
	}

	return reads
}

func (s analysisHTTP) readResult(t *testing.T, read resultRead, id string, status int, code string) map[string]any {
	t.Helper()
	return s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.token(read.scope), ""), status, code)
}

// exact is shown, also checked against the public schema when that check is on. It starts a process each time.
func (s analysisHTTP) exact(t *testing.T, read resultRead, id string) map[string]any {
	t.Helper()
	raw := s.shown(t, read, id)
	mustFitPublicSchema(t, read, raw)

	return exactObject(t, raw)
}

// shown is the body of a successful response. exactObject keeps every number of it as it was written.
func (s analysisHTTP) shown(t *testing.T, read resultRead, id string) []byte {
	t.Helper()
	response, err := s.client.Do(
		s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.token(read.scope), ""))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s = %d %.300s %v", read.name, response.StatusCode, raw, err)
	}

	return raw
}

func exactObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		t.Fatal(err)
	}

	return out
}

// publicSchemaCheck validates a body against a schema of the Context OpenAPI 3.0 document. JSON Schema has no
// nullable, so that is rewritten first.
const publicSchemaCheck = `
import json, sys, yaml
from jsonschema import Draft202012Validator
def convert(node):
    if isinstance(node, list):
        return [convert(item) for item in node]
    if not isinstance(node, dict):
        return node
    out = {name: convert(value) for name, value in node.items() if name != "nullable"}
    return {"anyOf": [{"type": "null"}, out]} if node.get("nullable") is True else out
loader = getattr(yaml, "CSafeLoader", yaml.SafeLoader)
document = yaml.load(open(sys.argv[1], encoding="utf-8"), loader)
schema = {"$ref": "#/components/schemas/" + sys.argv[2], "components": convert(document["components"])}
errors = list(Draft202012Validator(schema).iter_errors(json.load(sys.stdin.buffer)))
for error in errors[:5]:
    print(list(error.absolute_path), error.message[:300])
print("rejected" if errors else "accepted")
`

const contextOpenAPIEnvironment = "TRADING_REVIEW_TEST_CONTEXT_CORE_API"

// mustFitPublicSchema is opt-in: it needs the core-api.yaml of the adopted Context and a python with jsonschema.
func mustFitPublicSchema(t *testing.T, read resultRead, body []byte) {
	t.Helper()
	document := os.Getenv(contextOpenAPIEnvironment)
	if document == "" {
		return
	}
	schema := map[string]string{
		analysisReviewScope: "TradingReview", analysisMetricScope: "BehaviorMetric",
		analysisUnitsScope: "ReviewUnitPage", analysisUnitScope: "ReviewUnit",
		analysisPairsScope: "ExposureChangePairPage", analysisEvidenceScope: "ReviewUnitEvidencePage",
		ledgerGetScope: "LedgerRevision", ledgerListScope: "LedgerRevisionPage",
	}[read.scope]
	python := exec.CommandContext(t.Context(), "python", "-B", "-c", publicSchemaCheck, document, schema)
	python.Stdin = bytes.NewReader(body)
	python.Dir = t.TempDir()
	output, err := python.CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "accepted" {
		t.Fatalf("%s does not fit %s: %v\n%s", read.name, schema, err, output)
	}
}

// expectedResult is what both operations must show, built from the bytes Compute sent and the stored Run and
// Revision, and not from the rows the operations read.
func (s analysisHTTP) expectedResult(t *testing.T, runID int64) (review map[string]any, metrics map[string]any) {
	t.Helper()
	var payload []byte
	var revision, config, configHash, versions, capability, quality string
	var completed time.Time
	if err := s.pool.QueryRow(s.ctx, `SELECT
  (SELECT string_agg(c.content,''::bytea ORDER BY c.ordinal) FROM trading_analysis_result_chunks c WHERE c.run_id=a.id),
  r.id::text,a.analysis_config_json,a.analysis_config_hash,a.analytics_version_set_json,r.capability_json::text,
  r.quality_report_json::text,a.completed_at
FROM trading_analysis_runs a JOIN trading_ledger_revisions r ON r.id=a.ledger_revision_id WHERE a.id=$1`, runID).
		Scan(&payload, &revision, &config, &configHash, &versions, &capability, &quality, &completed); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(runID, 10)
	result := exactObject(t, payload)
	analysisConfig := exactObject(t, []byte(config))
	capabilities := exactObject(t, []byte(`{"is":`+capability+`}`))["is"]
	summary := exactObject(t, []byte(quality))
	summary["capability"] = capabilities

	shown := map[string][]map[string]any{}
	for _, item := range result["evidenceMembership"].([]any) {
		membership := item.(map[string]any)
		metric := membership["metricId"].(string)
		shown[metric] = append(shown[metric], membership)
	}
	metrics = map[string]any{}
	for _, item := range result["metrics"].([]any) {
		metric := maps(item.(map[string]any))
		metricID := metric["metricId"].(string)
		for _, private := range []string{"metricId", "scalarInputs", "relationIds", "membershipIds", "metricHash"} {
			delete(metric, private)
		}
		// The two lists of the exposure metric are in the payload and not in its public values.
		values := maps(metric["values"].(map[string]any))
		delete(values, "pairs")
		delete(values, "baselineGroups")
		metric["values"] = values
		slices.SortFunc(shown[metricID], func(a, b map[string]any) int {
			return slices.Compare(utf16.Encode([]rune(a["membershipId"].(string))),
				utf16.Encode([]rune(b["membershipId"].(string))))
		})
		items := []any{}
		for _, membership := range shown[metricID][:min(20, len(shown[metricID]))] {
			items = append(items, map[string]any{"reviewUnitId": membership["reviewUnitId"],
				"role": membership["role"], "exclusionReason": membership["exclusionReason"]})
		}
		overlay(metric, map[string]any{"id": metricID, "analysisRunId": id,
			"analysisPeriod": analysisConfig["analysisPeriod"], "capabilitySnapshot": capabilities,
			"memberships":      map[string]any{"items": items, "total": json.Number(strconv.Itoa(len(shown[metricID])))},
			"fundingTreatment": "EXCLUDED", "outcomeBasis": "NET_TRADING_PNL", "resultHash": result["resultHash"]})
		metrics[metricID] = metric
	}

	listed := []any{}
	for _, metricID := range resultMetrics {
		listed = append(listed, metrics[metricID])
	}
	review = map[string]any{
		"analysisRunId": id, "ledgerRevisionId": revision, "resultHash": result["resultHash"],
		"evidenceHash": result["evidenceHash"], "analysisPeriod": analysisConfig["analysisPeriod"],
		"qualitySummary": summary, "capabilitySnapshot": capabilities, "metrics": listed, "findings": []any{},
		"analyticsVersionSet": exactObject(t, []byte(versions)), "analysisConfig": analysisConfig,
		"analysisConfigHash": configHash, "lineage": nil, "fundingTreatment": "EXCLUDED",
		"outcomeBasis": "NET_TRADING_PNL", "createdAt": completed.UTC().Format(time.RFC3339Nano),
	}

	return review, metrics
}

// mustShowResult compares both operations with the received payload, field by field and with no other field.
func (s analysisHTTP) mustShowResult(t *testing.T, runID int64) {
	t.Helper()
	review, metrics := s.expectedResult(t, runID)
	id := strconv.FormatInt(runID, 10)
	for _, read := range resultReads() {
		var want any = review
		if read.scope == analysisMetricScope {
			want = metrics[read.name]
		}
		if got := s.exact(t, read, id); !reflect.DeepEqual(got, want) {
			gotText, _ := json.Marshal(got)
			wantText, _ := json.Marshal(want)
			t.Fatalf("%s = %.3000s\nwant %.3000s", read.name, gotText, wantText)
		}
	}
}

// publishedRig is a Run with a published result on a Revision that every kind of deletion can remove.
func publishedRig(t *testing.T, otherAccount int64) (sentRig, analysisHTTP, int64) {
	t.Helper()
	sent := newSentRig(t, otherAccount)
	sent.sendAll(t)
	r := receiptOn(t, trackingOn(t, sent.s))
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'`)
	runID := r.sealed(t, sent.runs["second"].ID)
	r.publishNow(t, runID)

	return sent, r.serve(t), runID
}

// ARQ-A03, and the last part of ARQ-A07: deleting only the original files changes nothing a result shows but whether
// the files are still there.
func TestAnalysisResultReadsShowThePublishedPayload(t *testing.T) {
	sent, s, runID := publishedRig(t, 9223372036854775806)
	s.mustShowResult(t, runID)
	s.mustShowUnits(t, runID)
	s.mustShowPairs(t, runID)
	s.mustShowEvidence(t, runID, "AVAILABLE")

	sent.deleteOriginal(t, sent.second)
	s.mustShowResult(t, runID)
	s.mustShowUnits(t, runID)
	s.mustShowPairs(t, runID)
	s.mustShowEvidence(t, runID, "DELETED")
}

// ARQ-A07: a read sees all of a result or is told that it is gone, whichever commits first.
func TestAnalysisResultReadsAndDeletionAreOrdered(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			sent, s, runID := publishedRig(t, scope.otherAccount)
			id := strconv.FormatInt(runID, 10)
			var during func()
			// The five reads below hold a connection each, besides those of the deletion.
			config := s.pool.Config()
			config.MaxConns = 5
			pool, err := pgxpool.NewWithConfig(s.ctx, config)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			queries, err := resultquery.New(resultquery.Options{
				Pool: pool, Snapshot: snapshotRunnerOf(t, pool),
				BindAccess: func(scope *database.Scope) record.Access {
					return &interleaved{Access: recordaccess.Bind(pool, scope), during: &during}
				},
				BindReview: func(scope *database.Scope) analysisreview.Reader { return recordreview.Bind(pool, scope) },
			})
			if err != nil {
				t.Fatal(err)
			}
			first := s.unitsOf(t, runID)[0]
			units := func() (contract.UnitPage, error) {
				return queries.Units(s.ctx, contract.UnitsQuery{OwnerID: owner, RunID: id, Size: 100})
			}
			unit := func() (contract.Unit, error) {
				return queries.Unit(s.ctx, contract.UnitQuery{OwnerID: owner, RunID: id, UnitID: first})
			}
			pairs := func() (contract.PairPage, error) {
				return queries.Pairs(s.ctx, contract.PairsQuery{OwnerID: owner, RunID: id, MetricID: metricExposure, Size: 100})
			}
			evidence := func() (contract.EvidencePage, error) {
				return queries.Evidence(s.ctx, contract.EvidenceQuery{OwnerID: owner, RunID: id, UnitID: first, Size: 100})
			}
			read := func() (contract.Review, contract.Metric, error) {
				review, reviewErr := queries.Review(s.ctx, contract.ReviewQuery{OwnerID: owner, RunID: id})
				during = nil
				metric, metricErr := queries.Metric(s.ctx,
					contract.MetricQuery{OwnerID: owner, RunID: id, MetricID: metricHolding})
				return review, metric, cmp.Or(reviewErr, metricErr)
			}
			review, metric, err := read()
			if err != nil || !reflect.DeepEqual(review.Metrics[2], metric) || metric.Memberships.Total == 0 {
				t.Fatal("before the deletion", err)
			}
			page, pageErr := units()
			one, oneErr := unit()
			listed, pairsErr := pairs()
			whole, evidenceErr := evidence()
			if err := cmp.Or(pageErr, oneErr, pairsErr, evidenceErr); err != nil || page.Total == 0 || one.ID != first ||
				len(listed.Items) != 2 || len(whole.Items) == 0 {
				t.Fatal("units, pairs and evidence before the deletion", page.Total, one.ID, len(listed.Items),
					len(whole.Items), err)
			}

			// The deletion is admitted and removes every row while each read is between its statements: the Review
			// starts the list, the list starts the unit, the unit the pairs, those the evidence, and that the deletion.
			erase := func() {
				during = nil
				scope.admit(t, sent.runRig)
				sent.finishDeletion(t, scope.request, func() tick {
					return deletionTick(t, sent.analysisRig, name, sent.effects(t, 5*time.Second))
				}, nil)
				if n := s.count(t, `SELECT count(*) FROM trading_analysis_results WHERE run_id=$1`, runID); n != 0 {
					t.Fatal("the deletion left the result")
				}
			}
			var gotUnit contract.Unit
			var gotPage contract.UnitPage
			var gotPairs contract.PairPage
			var gotEvidence contract.EvidencePage
			during = func() {
				during = func() {
					during = func() {
						during = func() {
							during = erase
							gotEvidence, evidenceErr = evidence()
						}
						gotPairs, pairsErr = pairs()
					}
					gotUnit, oneErr = unit()
				}
				gotPage, pageErr = units()
			}
			got, gone, err := read()
			if err := cmp.Or(pageErr, oneErr, pairsErr, evidenceErr); err != nil || !reflect.DeepEqual(gotPage, page) ||
				!reflect.DeepEqual(gotUnit, one) || !reflect.DeepEqual(gotPairs, listed) ||
				!reflect.DeepEqual(gotEvidence, whole) {
				t.Fatalf("a read lost what its snapshot had: %+v %+v %+v %+v %v", gotPage, gotUnit, gotPairs, gotEvidence, err)
			}
			if !reflect.DeepEqual(got, review) {
				t.Fatalf("a read lost what its snapshot had: %+v", got)
			}
			if !errors.Is(err, contract.ErrNotFound) && !errors.Is(err, contract.ErrDeleted) ||
				!reflect.DeepEqual(gone, contract.Metric{}) {
				t.Fatalf("after the deletion = %+v, %v", gone, err)
			}
			_, pageErr = units()
			_, oneErr = unit()
			_, pairsErr = pairs()
			_, evidenceErr = evidence()
			for _, err := range []error{pageErr, oneErr, pairsErr, evidenceErr} {
				if !errors.Is(err, contract.ErrNotFound) && !errors.Is(err, contract.ErrDeleted) {
					t.Fatal("units, pairs and evidence after the deletion", err)
				}
			}
		})
	}
}

func (a analysisRig) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := a.pool.QueryRow(a.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

// storeMetric writes a Metric and its memberships as reception stores them.
func (a analysisRig) storeMetric(t *testing.T, runID int64, id, projection string, memberships ...membershipRow) {
	t.Helper()
	a.exec(t, `INSERT INTO trading_analysis_result_metrics (run_id,metric_id,projection_json) VALUES ($1,$2,$3)`,
		runID, id, projection)
	for _, m := range memberships {
		a.exec(t, `INSERT INTO trading_analysis_result_memberships
(run_id,membership_id,sort_key,metric_id,role,review_unit_id,exclusion_reason) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			runID, m.id, utf16Key(m.id), id, m.role, m.unit, m.reason)
	}
}

type membershipRow struct {
	id, role, unit string
	reason         *string
}

func utf16Key(text string) []byte {
	var key []byte
	for _, unit := range utf16.Encode([]rune(text)) {
		key = append(key, byte(unit>>8), byte(unit))
	}

	return key
}

func projectionOf(id, status, eligibility, counts, values string) string {
	return `{"definitionId":"` + id + `","definitionVersion":"1","excludedCount":` + strings.Split(counts, ",")[2] +
		`,"eligibleCount":` + strings.Split(counts, ",")[1] + `,"excludedReasonCounts":{"ONGOING_EPISODE":0},` +
		`"findingEligibility":"` + eligibility + `","id":"` + id + `","populationCount":` + strings.Split(counts, ",")[0] +
		`,"requiredCapabilities":["CLOSED_OUTCOME"],"status":"` + status + `","values":` + values + `}`
}

const (
	reentryValues = `{"differentInstrumentRelatedEntryCount":0,"differentSymbolCount":0,"elapsedTimeDistribution":` +
		`{"count":9007199254740993,"maximum":{"denominator":"3","numerator":"123456789012345678901234567890"},` +
		`"mean":{"denominator":"1","numerator":"0"},"median":{"denominator":"7","numerator":"-1"},` +
		`"minimum":{"denominator":"1","numerator":"0"},"p25":{"denominator":"1","numerator":"0"},` +
		`"p75":{"denominator":"1","numerator":"0"}},"eligibleLossCount":9007199254740993,` +
		`"entryWithinWindowRate":{"denominator":"3","numerator":"0"},"lossWithEntryCount":0,"relatedEntryCount":0,` +
		`"sameInstrumentRelatedEntryCount":0,"sameSymbolCount":0}`
	exposureValues = `{"absoluteDeltaByCurrency":[],"decreasedCount":0,"equalCount":0,"increasedCount":0,` +
		`"medianNextEntryVsLossEpisodeRatio":null,"pairCount":23,"percentageDeltaDistribution":null,` +
		`"ratioDistribution":null}`
	holdingValues = `{"breakevenCount":0,"lossCount":1,"lossDistribution":{"count":0,"maximum":null,"mean":null,` +
		`"median":null,"minimum":null,"p25":null,"p75":null},"medianDifferenceMicroseconds":null,"medianRatio":null,` +
		`"medianRatioReason":"ZERO_DENOMINATOR","unavailableCount":0,"winCount":0,"winDistribution":null}`
)

// showable stores a published result whose Metrics have each state, 20, 0 and 21 memberships, and 23 pairs.
func (a analysisRig) showable(t *testing.T, runID int64) {
	t.Helper()
	a.finish(t, runID, "COMPLETED")
	a.storeResultHeader(t, runID, 7, "PUBLISHED")

	var twenty, more []membershipRow
	for i := range 20 {
		n := strconv.Itoa(10 + i)
		twenty = append(twenty, membershipRow{metricReentry + ":" + n, "SUBJECT", "unit-" + n, nil})
	}
	// A supplementary character is above U+FF5E as a code point and in UTF-8, and below it in UTF-16. The last ID
	// of the preview and the one that is left out are such a pair.
	reason := "ONGOING_EPISODE"
	for i := range 19 {
		n := strconv.Itoa(10 + i)
		more = append(more, membershipRow{metricHolding + ":" + n, "EXCLUDED", "unit-" + n, &reason})
	}
	more = append(more, membershipRow{metricHolding + ":\uff5e", "SUBJECT", "unit-\uff5e", nil},
		membershipRow{metricHolding + ":\U0001f600", "PRIOR_BASELINE", "unit-\U0001f600", nil})
	slices.Reverse(more)

	a.storeMetric(t, runID, metricHolding, projectionOf(metricHolding, "INSUFFICIENT_SAMPLE",
		"INELIGIBLE_METRIC_STATUS", "21,2,19", holdingValues), more...)
	a.storeMetric(t, runID, metricReentry, projectionOf(metricReentry, "AVAILABLE", "INELIGIBLE_SAMPLE",
		"9007199254740993,9007199254740993,0", reentryValues), twenty...)
	a.storeMetric(t, runID, metricExposure, projectionOf(metricExposure, "MISSING_CAPABILITY",
		"INELIGIBLE_METRIC_STATUS", "0,0,0", exposureValues))
	a.storePairs(t, runID, 23)

	for _, m := range twenty {
		a.storeUnit(t, runID, m.unit, true)
	}
	a.storeUnit(t, runID, "unit-\uff5e", false)
	a.storeUnit(t, runID, "unit-\U0001f600", false)
	a.storeEvidence(t, "unit-10", 23)
}

// ARQ-A04.
func TestAnalysisResultReadsKeepEveryValue(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	s.showable(t, run.ID)
	id := strconv.FormatInt(run.ID, 10)

	for _, c := range []struct {
		id, status, values string
		counts             [3]string
		total, shown       int
		last               map[string]any
	}{
		{metricReentry, "AVAILABLE", reentryValues, [3]string{"9007199254740993", "9007199254740993", "0"}, 20, 20,
			map[string]any{"reviewUnitId": "unit-29", "role": "SUBJECT", "exclusionReason": nil}},
		{metricExposure, "MISSING_CAPABILITY", exposureValues, [3]string{"0", "0", "0"}, 0, 0, nil},
		{metricHolding, "INSUFFICIENT_SAMPLE", holdingValues, [3]string{"21", "2", "19"}, 21, 20,
			map[string]any{"reviewUnitId": "unit-\U0001f600", "role": "PRIOR_BASELINE", "exclusionReason": nil}},
	} {
		got := s.exact(t, resultRead{c.id, analysisMetricScope, "/metrics/" + c.id}, id)
		if got["status"] != c.status || !reflect.DeepEqual(got["values"], any(exactObject(t, []byte(c.values)))) ||
			got["populationCount"] != json.Number(c.counts[0]) || got["eligibleCount"] != json.Number(c.counts[1]) ||
			got["excludedCount"] != json.Number(c.counts[2]) ||
			!reflect.DeepEqual(got["excludedReasonCounts"], map[string]any{"ONGOING_EPISODE": json.Number("0")}) {
			t.Fatal(c.id, got)
		}
		memberships := got["memberships"].(map[string]any)
		items := memberships["items"].([]any)
		if memberships["total"] != json.Number(strconv.Itoa(c.total)) || len(items) != c.shown || len(memberships) != 2 {
			t.Fatal(c.id, "memberships", memberships["total"], len(items))
		}
		if c.last != nil && !reflect.DeepEqual(items[19], any(c.last)) {
			t.Fatal(c.id, "last shown membership", items[19])
		}
		if c.id == metricHolding && items[0].(map[string]any)["exclusionReason"] != "ONGOING_EPISODE" {
			t.Fatal("exclusion reason", items[0])
		}

		review := s.exact(t, resultReads()[0], id)
		if listed := review["metrics"].([]any)[slices.Index(resultMetrics, c.id)]; !reflect.DeepEqual(listed, any(got)) {
			t.Fatal("the Review shows another Metric", listed, got)
		}
	}
}

// ARQ-A01 and ARQ-A02: every read of a result refuses the same things in the same order.
func TestAnalysisResultReadsShareOneJudgement(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	id := strconv.FormatInt(run.ID, 10)
	all := func(t *testing.T, id string, status int, code string) {
		t.Helper()
		for _, read := range everyRead() {
			s.readResult(t, read, id, status, code)
		}
	}
	unavailable := func(t *testing.T, retryable bool) {
		t.Helper()
		for _, read := range everyRead() {
			if body := s.readResult(t, read, id, 409, "RESULT_NOT_AVAILABLE"); body["retryable"] != retryable {
				t.Fatal(read.name, body)
			}
		}
	}

	scopes := []string{analysisAdmitScope, analysisGetScope, analysisListScope, analysisReviewScope, analysisMetricScope,
		analysisUnitsScope, analysisUnitScope, analysisPairsScope, analysisEvidenceScope}
	for _, read := range everyRead() {
		path := analysisRunPath + id + read.suffix
		for _, scope := range scopes {
			if scope != read.scope {
				s.send(t, s.request(t, http.MethodGet, path, s.token(scope), ""), 401, "USER_DELEGATION_INVALID")
			}
		}
		s.send(t, s.request(t, http.MethodGet, path, s.identity.sign(importAudience, read.scope), ""),
			401, "USER_DELEGATION_INVALID")
	}
	for path, scope := range map[string]string{
		analysisRunPath + id: analysisReviewScope, s.listPath(""): analysisMetricScope,
	} {
		s.send(t, s.request(t, http.MethodGet, path, s.token(scope), ""), 401, "USER_DELEGATION_INVALID")
	}
	if s.identity.calls.Load() != 0 {
		t.Fatal("a refused profile reached the authority")
	}

	// A denied Member is told so without the database, which an admitted one cannot be served without.
	s.ddl(t, `ALTER TABLE trading_analysis_runs RENAME TO moved`)
	s.identity.denied.Store(true)
	all(t, id, 403, "MEMBER_ACCESS_DENIED")
	s.identity.denied.Store(false)
	all(t, id, 503, "TRADING_REVIEW_UNAVAILABLE")
	s.ddl(t, `ALTER TABLE moved RENAME TO trading_analysis_runs`)

	for _, read := range everyRead() {
		for _, suffix := range []string{"?owner=1", "?"} {
			s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+read.suffix+suffix, s.token(read.scope), ""),
				400, "REQUEST_INVALID")
		}
		s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.token(read.scope), "{}"),
			400, "REQUEST_INVALID")
		s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.foreign(read.scope), ""),
			404, "RESOURCE_NOT_FOUND")
	}
	// An unknown Metric is a malformed request for any Run.
	for _, metric := range []string{"UNKNOWN", strings.ToLower(metricHolding), "%57IN_LOSS_HOLDING_DURATION_DIFFERENCE"} {
		for _, run := range []string{id, "1"} {
			s.readResult(t, resultRead{metric, analysisMetricScope, "/metrics/" + metric}, run, 400, "REQUEST_INVALID")
			s.readResult(t, resultRead{metric, analysisPairsScope, "/metrics/" + metric + "/pairs"}, run, 400, "REQUEST_INVALID")
		}
	}
	for _, absent := range []string{"1", "0" + id, "not-a-run"} {
		all(t, absent, 404, "RESOURCE_NOT_FOUND")
	}

	unavailable(t, true)
	s.exec(t, `UPDATE trading_analysis_runs SET status='RUNNING',progress_stage='PERSISTING_RESULT' WHERE id=$1`, run.ID)
	s.storeResultHeader(t, run.ID, 7, "SEALED")
	unavailable(t, true)
	s.finish(t, run.ID, "FAILED")
	unavailable(t, false)

	// A COMPLETED Run whose result is not whole is a fault, and nothing is left out or filled in for it.
	// Published Revisions refuse a change, and here two of them are damaged.
	s.ddl(t, `ALTER TABLE trading_ledger_revisions DISABLE TRIGGER USER`)
	unitsOnly := map[string]int{"units": 500, "unit": 500}
	evidenceOnly := map[string]int{"evidence": 500}
	pairsOnly := map[string]int{"pairs": 500}
	reviewOnly := func(metric string) map[string]int {
		return map[string]int{"review": 500, metric: 500}
	}
	for _, c := range []struct {
		name, change string
		// broken are the reads that need what the change removed; nil is all of them.
		broken map[string]int
	}{
		{"nothing", ``, map[string]int{}},
		{"no header", `DELETE FROM trading_analysis_results`, nil},
		{"sealed header", `UPDATE trading_analysis_results SET status='SEALED',published_at=NULL`, nil},
		{"result hash", `UPDATE trading_analysis_results SET result_hash=repeat('Z',64)`, nil},
		{"evidence hash", `UPDATE trading_analysis_results SET evidence_hash='short'`, nil},
		{"no metric", `DELETE FROM trading_analysis_result_metrics WHERE metric_id='` + metricExposure + `'`,
			map[string]int{"review": 500, metricExposure: 500, "pairs": 500}},
		{"no pairs", `DELETE FROM trading_analysis_result_pairs`, pairsOnly},
		{"no last pair", `DELETE FROM trading_analysis_result_pairs WHERE ordinal=22`, pairsOnly},
		{"a pair too many", `INSERT INTO trading_analysis_result_pairs
SELECT run_id,23,pair_json FROM trading_analysis_result_pairs WHERE ordinal=22`, pairsOnly},
		{"a gap between pairs", `UPDATE trading_analysis_result_pairs SET ordinal=23 WHERE ordinal=7`, pairsOnly},
		{"another pair count", `UPDATE trading_analysis_result_metrics
SET projection_json=replace(projection_json,'"pairCount":23','"pairCount":22') WHERE metric_id='` + metricExposure + `'`,
			pairsOnly},
		{"no pair count", `UPDATE trading_analysis_result_metrics
SET projection_json=replace(projection_json,'"pairCount":23,','') WHERE metric_id='` + metricExposure + `'`, pairsOnly},
		{"pair with its group", `UPDATE trading_analysis_result_pairs
SET pair_json=replace(pair_json,'"currency"','"baselineGroupId":null,"currency"') WHERE ordinal=0`, pairsOnly},
		{"pair without a value", `UPDATE trading_analysis_result_pairs
SET pair_json=(pair_json::jsonb-'baselineReason')::text WHERE ordinal=0`, pairsOnly},
		{"metric of another definition", `UPDATE trading_analysis_result_metrics
SET projection_json=replace(projection_json,'"id":"WIN_','"id":"LOSS_') WHERE metric_id='` + metricHolding + `'`,
			reviewOnly(metricHolding)},
		{"metric without its values", `UPDATE trading_analysis_result_metrics
SET projection_json=(projection_json::jsonb-'values')::text WHERE metric_id='` + metricReentry + `'`,
			reviewOnly(metricReentry)},
		{"metric without a count", `UPDATE trading_analysis_result_metrics
SET projection_json=(projection_json::jsonb-'eligibleCount')::text WHERE metric_id='` + metricReentry + `'`,
			reviewOnly(metricReentry)},
		{"private property", `UPDATE trading_analysis_result_metrics
SET projection_json=replace(projection_json,'"status"','"metricHash":"a","status"') WHERE metric_id='` +
			metricReentry + `'`, reviewOnly(metricReentry)},
		{"quality", `UPDATE trading_ledger_revisions SET quality_report_json=quality_report_json-'qualityStatus'`,
			map[string]int{"review": 500}},
		{"capability", `UPDATE trading_ledger_revisions SET capability_json='{}'`,
			map[string]int{"review": 500, metricReentry: 500, metricExposure: 500, metricHolding: 500}},
		{"no unit in the Revision", `DELETE FROM trading_ledger_analytics_supplement WHERE review_unit_id='unit-10';
DELETE FROM trading_ledger_review_units WHERE review_unit_id='unit-10'`,
			map[string]int{"units": 500, "unit": 500, "evidence": 500}},
		{"unit under another ID", `UPDATE trading_ledger_review_units
SET unit_json=jsonb_set(unit_json,'{reviewUnitId}','"unit-11"') WHERE review_unit_id='unit-10'`, unitsOnly},
		{"unit without a direction", `UPDATE trading_ledger_review_units SET unit_json=unit_json-'direction'
WHERE review_unit_id='unit-10'`, unitsOnly},
		{"unit with a broken amount", `UPDATE trading_ledger_review_units
SET unit_json=unit_json#-'{netTradingPnl,sourceScale}' WHERE review_unit_id='unit-10'`, unitsOnly},
		{"unit without its supplement", `DELETE FROM trading_ledger_analytics_supplement WHERE review_unit_id='unit-10'`,
			evidenceOnly},
		{"unit without its allocations", `UPDATE trading_ledger_review_units SET unit_json=unit_json-'allocations'
WHERE review_unit_id='unit-10'`, evidenceOnly},
		{"unit with an allocation less", `UPDATE trading_ledger_review_units SET unit_json=unit_json#-'{allocations,22}'
WHERE review_unit_id='unit-10'`, evidenceOnly},
		{"unit without a membership", `DELETE FROM trading_analysis_result_memberships WHERE review_unit_id='unit-10'`,
			evidenceOnly},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, table := range []string{"_metrics", "_memberships", "_units", "_pairs", "s"} {
				s.ddl(t, `DELETE FROM trading_analysis_result`+table)
			}
			s.showable(t, run.ID)
			var capability, quality string
			if err := s.pool.QueryRow(s.ctx, `SELECT capability_json::text,quality_report_json::text
FROM trading_ledger_revisions WHERE id=$1::uuid`, s.revision).Scan(&capability, &quality); err != nil {
				t.Fatal(err)
			}
			if c.name == "no header" {
				s.exec(t, `DELETE FROM trading_analysis_result_memberships`)
				s.exec(t, `DELETE FROM trading_analysis_result_metrics`)
				s.exec(t, `DELETE FROM trading_analysis_result_units`)
				s.exec(t, `DELETE FROM trading_analysis_result_pairs`)
			}
			if c.change != "" {
				s.ddl(t, c.change)
			}

			for _, read := range everyRead() {
				status, code := 200, ""
				if c.broken == nil || c.broken[read.name] != 0 {
					status, code = 500, "INTERNAL_ERROR"
				}
				s.readResult(t, read, id, status, code)
			}
			s.exec(t, `UPDATE trading_ledger_revisions SET capability_json=$2::text::jsonb,
quality_report_json=$3::text::jsonb WHERE id=$1::uuid`, s.revision, capability, quality)
		})
	}

	// The access is judged before the state and the result of the Run.
	s.exec(t, `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=$1`, s.session)
	all(t, id, 410, "RESOURCE_DELETED")
	s.finish(t, run.ID, "FAILED")
	all(t, id, 410, "RESOURCE_DELETED")
	for _, read := range everyRead() {
		s.send(t, s.request(t, http.MethodGet, analysisRunPath+id+read.suffix, s.foreign(read.scope), ""),
			404, "RESOURCE_NOT_FOUND")
	}
}

// A READ COMMITTED Runner cannot give one snapshot, and an adapter of another isolation reads nothing.
func TestAnalysisResultReadsNeedOneSnapshot(t *testing.T) {
	a := newAnalysisRig(t)
	run := a.mustAdmit(t, a.command("key"))
	weak, err := resultquery.New(resultquery.Options{
		Pool: a.pool, Snapshot: a.runner,
		BindAccess: func(scope *database.Scope) record.Access { return recordaccess.Bind(a.pool, scope) },
		BindReview: func(scope *database.Scope) analysisreview.Reader { return recordreview.Bind(a.pool, scope) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := weak.Review(context.Background(), contract.ReviewQuery{
		OwnerID: owner, RunID: strconv.FormatInt(run.ID, 10),
	}); err != contract.ErrUnavailable {
		t.Fatal(err)
	}
	if key := hex.EncodeToString(utf16Key("\U0001f600")); key != "d83dde00" {
		t.Fatal("the fixture key is not UTF-16BE", key)
	}
}
