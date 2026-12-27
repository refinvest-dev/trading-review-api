package importcreate_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// Unit U10: receiving the result of a completed job into a sealed stage. The acceptance criteria are ARP-A04,
// ARP-A05 and ARP-A06 of the design. The contract's own vector is reproduced by the unit tests of the feature.

const (
	resultNode      = 41
	resultMediaType = "application/vnd.refinvest.trading-analytics+json"
)

// computeResult is what Compute holds of one completed job.
type computeResult struct {
	runID      int64
	payloadID  string
	payload    []byte
	descriptor map[string]any
}

// computeResults serves the two result operations and the acknowledgement.
type computeResults struct {
	computeRoutes
	mu      sync.Mutex
	acks    ackLog
	results map[string]computeResult // by job ID
	asked   []string
	// describe and deliver may answer instead of the default by returning true.
	describe func(http.ResponseWriter, *http.Request, computeResult) bool
	deliver  func(http.ResponseWriter, *http.Request, computeResult) bool
}

func (f *computeResults) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.refuses(w, r) {
		return
	}
	if r.Method == http.MethodPost {
		f.acknowledge(w, r)
		return
	}
	f.mu.Lock()
	f.asked = append(f.asked, r.URL.Path)
	describe, deliver := f.describe, f.deliver
	jobID, described := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, statusPath), "/result")
	found, ok := f.results[jobID]
	payloadID, delivered := strings.CutPrefix(r.URL.Path, "/trading-review/terminal-payloads/")
	for _, stored := range f.results {
		if delivered && stored.payloadID == payloadID {
			found, ok = stored, true
		}
	}
	f.mu.Unlock()

	switch {
	case r.Method != http.MethodGet || r.Header.Get("X-Internal-Api-Key") != computeCredential || !ok:
		w.WriteHeader(http.StatusNotImplemented)
	case described && (describe == nil || !describe(w, r, found)):
		answer(w, http.StatusOK, found.descriptor)
	case delivered && r.Header.Get("Accept") != resultMediaType:
		w.WriteHeader(http.StatusNotAcceptable)
	case delivered && (deliver == nil || !deliver(w, r, found)):
		deliverBytes(w, found.payload)
	}
}

func deliverBytes(w http.ResponseWriter, payload []byte) {
	w.Header().Set("Content-Type", resultMediaType)
	_, _ = w.Write(payload)
}

type respond = func(http.ResponseWriter, *http.Request, computeResult) bool

func (f *computeResults) with(describe, deliver respond) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.describe, f.deliver, f.asked = describe, deliver, nil
}

func (f *computeResults) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.asked)
}

// refusing answers with an error of Compute.
func refusing(status int, code string) respond {
	return func(w http.ResponseWriter, _ *http.Request, _ computeResult) bool {
		answer(w, status, map[string]any{"code": code})
		return true
	}
}

// describing changes one value of the descriptor.
func describing(name string, value any) respond {
	return func(w http.ResponseWriter, _ *http.Request, r computeResult) bool {
		changed := maps(r.descriptor)
		changed[name] = value
		answer(w, http.StatusOK, changed)
		return true
	}
}

type receiptRig struct {
	trackingRig
	results      *computeResults
	resultServer *httptest.Server
	publication  *publication.Publication
	// morePairs are pairs without a baseline that a result has before its two others.
	morePairs int
	// alter changes a membership before the result is hashed.
	alter func(membership map[string]any)
}

func newReceiptRig(t *testing.T) receiptRig {
	t.Helper()

	return receiptOn(t, newTrackingRig(t))
}

func receiptOn(t *testing.T, tr trackingRig) receiptRig {
	t.Helper()
	tr.installResultStorage(t)

	r := receiptRig{trackingRig: tr, results: &computeResults{results: map[string]computeResult{}}}
	r.resultServer = httptest.NewTLSServer(r.results)
	t.Cleanup(r.resultServer.Close)
	r.publication = r.receiver(t, r.pool, r.runner)

	return r
}

// installResultStorage adds what a result is stored in and the node that allocates its ID.
func (a analysisRig) installResultStorage(t *testing.T) {
	t.Helper()
	var present bool
	if err := a.pool.QueryRow(a.ctx, `SELECT to_regclass('trading_analysis_results') IS NOT NULL`).
		Scan(&present); err != nil {
		t.Fatal(err)
	}
	if !present {
		a.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	}
	if err := a.pool.QueryRow(a.ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
WHERE table_schema=current_schema() AND table_name='trading_books' AND column_name='latest_analysis_run_id')`).
		Scan(&present); err != nil {
		t.Fatal(err)
	}
	if !present {
		a.installMigrations(t, "tradingrecord/"+pointerMigration)
	}
	a.installMigrations(t, "analysis/0014_result_receipt.sql")
	a.ddl(t, `CREATE TABLE trading_review_snowflake_nodes(node_id bigint PRIMARY KEY,last_millisecond bigint NOT NULL,
sequence bigint NOT NULL); INSERT INTO trading_review_snowflake_nodes VALUES (41,-1,0)`)
}

// receiver is one Worker over the same database, disk and Compute.
func (r receiptRig) receiver(t *testing.T, pool *pgxpool.Pool, runner *database.Runner) *publication.Publication {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(r.resultServer.Certificate())
	built, release, err := bootstrap.NewAnalysisPublication(pool, runner, bootstrap.AnalysisPublicationSettings{
		WorkspaceRoot: r.workspace, SnowflakeNode: resultNode, SnowflakeTimeout: 5 * time.Second,
		ComputeOrigin: r.resultServer.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return computeCredential, nil },
		RequestTimeout: 5 * time.Second, TransferTimeout: 20 * time.Second, Lease: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	return built
}

// completed takes a new Run to RESULT_READY with a valid result waiting at Compute.
func (r receiptRig) completed(t *testing.T, index int) int64 {
	t.Helper()
	runID := r.submitted(t, index)
	r.complete(t, runID, 0)

	return runID
}

// complete ends the job of a submitted Run. The payload gets padding bytes of whitespace, which JSON allows.
func (r receiptRig) complete(t *testing.T, runID int64, padding int) {
	t.Helper()
	jobID := r.tracked(t, runID).job
	var job map[string]any
	r.compute.mu.Lock()
	for _, stored := range r.compute.jobs {
		if stored["jobId"] == jobID {
			job = maps(stored)
		}
	}
	r.compute.mu.Unlock()
	result := r.resultOf(t, runID, job, padding)
	r.results.mu.Lock()
	r.results.results[jobID] = result
	r.results.mu.Unlock()

	r.due(t, runID)
	r.compute.observeWith(reports(func(job map[string]any) {
		job["status"], job["terminalPayloadId"] = "COMPLETED", result.payloadID
		job["resultHash"] = result.descriptor["resultHash"]
	}))
	r.poll(t, nil)
	r.compute.observeWith(nil)
	if got := r.tracked(t, runID); got.phase != "RESULT_READY" || got.stage != "PERSISTING_RESULT" {
		t.Fatalf("completed = %+v", got)
	}
}

// resultOf builds a small result of the Run's Revision that keeps every rule of the contract: each review unit is
// classified and is a subject of the holding metric, one of them is excluded from the reentry metric, and the
// exposure metric has two pairs of the same units, of which only the second has a prior baseline.
func (r receiptRig) resultOf(t *testing.T, runID int64, job map[string]any, padding int) computeResult {
	t.Helper()
	units, evidence := r.revisionEvidence(t, runID)
	const reentry, exposure, holding = "ENTRY_WITHIN_WINDOW_AFTER_LOSS", "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS",
		"WIN_LOSS_HOLDING_DURATION_DIFFERENCE"
	hashOf := func(value any) string {
		sum, err := canonicaljson.Hash(value)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	count := func(n int) json.Number { return json.Number(strconv.Itoa(n)) }
	null := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			out[name] = nil
		}
		return out
	}
	with := func(values map[string]any, zero ...string) map[string]any {
		for _, name := range zero {
			values[name] = count(0)
		}
		return values
	}

	membership := func(metric, unit, role string, reason any) map[string]any {
		id, reasons := metric+":"+unit+":"+role+":", []any{}
		if text, ok := reason.(string); ok {
			id, reasons = id+text, []any{text}
		}
		out := map[string]any{"membershipId": id, "metricId": metric, "reviewUnitId": unit, "role": role,
			"exclusionReason": reason, "reasons": reasons, "allocationRecordIds": evidence[unit].allocations,
			"canonicalRecordIds": evidence[unit].records, "sourceEvidenceSnapshotIds": evidence[unit].snapshots}
		if r.alter != nil {
			r.alter(out)
		}
		return out
	}
	memberships, outcomes, observations := []any{}, []any{}, []any{}
	excluded := membership(reentry, units[0], "EXCLUDED", "ONGOING_EPISODE")
	baseline := membership(exposure, units[0], "PRIOR_BASELINE", nil)
	memberships = append(memberships, excluded, baseline)
	holders := []any{}
	for _, unit := range units {
		subject := membership(holding, unit, "SUBJECT", nil)
		memberships = append(memberships, subject)
		holders = append(holders, subject["membershipId"])
		outcomes = append(outcomes, map[string]any{"reviewUnitId": unit, "outcome": "UNAVAILABLE",
			"netTradingPnl": nil, "settlementCurrency": nil, "allocatedReportedPnl": []any{}, "allocatedFees": []any{},
			"membershipId": subject["membershipId"]})
		observations = append(observations, map[string]any{"observationId": holding + ":" + unit + ":0",
			"definitionId": holding, "definitionVersion": "1", "subjectReviewUnitIds": []any{unit},
			"observedAt": "2025-02-01T00:00:00Z", "attributes": []any{}, "relationIds": []any{},
			"membershipIds": []any{subject["membershipId"]}})
	}

	values := map[string]any{
		reentry: with(null("entryWithinWindowRate", "elapsedTimeDistribution"), "eligibleLossCount",
			"lossWithEntryCount", "relatedEntryCount", "sameSymbolCount", "differentSymbolCount",
			"sameInstrumentRelatedEntryCount", "differentInstrumentRelatedEntryCount"),
		exposure: with(null("medianNextEntryVsLossEpisodeRatio", "ratioDistribution", "percentageDeltaDistribution"),
			"pairCount", "increasedCount", "equalCount", "decreasedCount"),
		holding: with(null("winDistribution", "lossDistribution", "medianDifferenceMicroseconds", "medianRatio",
			"medianRatioReason"), "winCount", "lossCount", "breakevenCount", "unavailableCount"),
	}
	values[exposure].(map[string]any)["absoluteDeltaByCurrency"] = []any{}
	entry := units[len(units)-1]
	groupID := evidence[entry].instrument + ":" + evidence[entry].direction + ":USDT"
	one, zero := map[string]any{"numerator": "1", "denominator": "1"}, map[string]any{"numerator": "0", "denominator": "1"}
	pairIn := func(currency string, group any, baselines int) map[string]any {
		return map[string]any{"lossId": units[0], "entryId": entry, "currency": currency, "lossNotional": "1",
			"entryNotional": "1", "absoluteDelta": "0", "ratio": one, "percentageDelta": zero, "sameInstrument": true,
			"sameDirection": true, "baselineGroupId": group, "baselineEpisodeCount": count(baselines),
			"baselineMedian": nil, "baselineRatio": nil, "baselineDelta": nil,
			"baselineReason": "INSUFFICIENT_PRIOR_BASELINE"}
	}
	pairs := []any{}
	for n := range r.morePairs {
		pairs = append(pairs, pairIn(fmt.Sprintf("A%06d", n), nil, 0))
	}
	pairs = append(pairs, pairIn("BTC", nil, 0), pairIn("USDT", groupID, 1))
	overlay(values[exposure].(map[string]any), map[string]any{
		"pairCount": count(len(pairs)), "equalCount": count(len(pairs)),
		"baselineGroups": []any{map[string]any{"baselineGroupId": groupID, "instrumentId": evidence[entry].instrument,
			"direction": evidence[entry].direction, "currency": "USDT", "episodeIds": []any{units[0]}}},
		"pairs": pairs,
	})
	metrics := []any{}
	for _, id := range []string{reentry, exposure, holding} {
		metric := map[string]any{"metricId": id, "definitionId": id, "definitionVersion": "1",
			"status": "INSUFFICIENT_SAMPLE", "findingEligibility": "INELIGIBLE_METRIC_STATUS",
			"requiredCapabilities": []any{"CLOSED_OUTCOME"}, "populationCount": count(0), "eligibleCount": count(0),
			"excludedCount": count(0), "excludedReasonCounts": map[string]any{}, "scalarInputs": []any{},
			"relationIds": []any{}, "membershipIds": []any{}, "values": values[id]}
		switch id {
		case reentry:
			metric["populationCount"], metric["excludedCount"] = count(1), count(1)
			metric["excludedReasonCounts"] = map[string]any{"ONGOING_EPISODE": count(1)}
			metric["membershipIds"] = []any{excluded["membershipId"]}
		case exposure:
			metric["populationCount"], metric["eligibleCount"] = count(1), count(1)
			metric["membershipIds"] = []any{baseline["membershipId"]}
		case holding:
			metric["populationCount"], metric["eligibleCount"] = count(len(units)), count(len(units))
			metric["membershipIds"] = holders
		}
		metric["metricHash"] = hashOf(metric)
		metrics = append(metrics, metric)
	}

	counts, digests := map[string]any{}, []any{}
	for _, section := range []struct {
		name, count string
		items       []any
	}{
		{"EVIDENCE_MEMBERSHIPS", "evidenceMembershipCount", memberships}, {"FINDINGS", "findingCount", []any{}},
		{"METRICS", "metricCount", metrics}, {"OBSERVATIONS", "observationCount", observations},
		{"OUTCOME_CLASSIFICATIONS", "outcomeClassificationCount", outcomes}, {"RELATIONS", "relationCount", []any{}},
	} {
		counts[section.count] = count(len(section.items))
		digests = append(digests, map[string]any{"sectionType": section.name, "itemCount": count(len(section.items)),
			"hashSpecificationVersion": "TRADING_ANALYTICS_RESULT_HASH_V2", "sectionHash": hashOf(section.items)})
	}
	shared := map[string]any{
		"analysisConfigHash": job["analysisConfigHash"], "inputHash": job["expectedInputHash"],
		"inputHashSpecificationVersion":  job["inputHashSpecificationVersion"],
		"targetVersionSet":               job["targetVersionSet"],
		"resultSchemaVersion":            "TRADING_ANALYTICS_RESULT_SCHEMA_V2",
		"resultHashSpecificationVersion": "TRADING_ANALYTICS_RESULT_HASH_V2",
		"counts":                         counts, "sectionDigests": digests,
	}
	resultHash := hashOf(shared)
	envelope := maps(shared)
	overlay(envelope, map[string]any{
		"jobId": job["jobId"], "coreLogicalJobId": job["coreLogicalJobId"],
		"coreAnalysisRunId": job["coreAnalysisRunId"], "attemptToken": job["attemptToken"],
		"deletionGeneration": count(0), "evidenceHash": digests[0].(map[string]any)["sectionHash"],
		"resultHash": resultHash, "createdAt": "2026-12-25T00:00:00Z",
	})

	root := maps(envelope)
	overlay(root, map[string]any{
		"status": "COMPLETED", "resultDigestManifest": shared, "outcomeClassifications": outcomes,
		"observations": observations, "metrics": metrics, "relations": []any{}, "evidenceMembership": memberships,
		"findings": []any{}, "terminalAt": "2026-12-25T00:00:00Z",
	})
	payload, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	payload = append(payload, bytes.Repeat([]byte(" "), padding)...)
	sum := sha256.Sum256(payload)

	descriptor := maps(envelope)
	payloadID := "payload-" + strconv.FormatInt(runID, 10)
	overlay(descriptor, map[string]any{
		"payloadId": payloadID, "transportMode": "SINGLE_RESOURCE",
		"resultDeliveryPolicyVersion": "ANALYTICS_RESULT_DELIVERY_V1", "mediaType": resultMediaType,
		"contentEncoding": "identity", "byteSize": len(payload), "payloadSha256": hex.EncodeToString(sum[:]),
		"expiresAt": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339Nano),
	})

	return computeResult{runID: runID, payloadID: payloadID, payload: payload, descriptor: descriptor}
}

type unitEvidence struct {
	instrument, direction           string
	allocations, records, snapshots []any
}

// revisionEvidence are the review units of the Run's Revision, sorted, and what each was made from.
func (r receiptRig) revisionEvidence(t *testing.T, runID int64) ([]string, map[string]unitEvidence) {
	t.Helper()
	var request analyticsrevision.Request
	if err := r.pool.QueryRow(r.ctx, `SELECT owner_member_id::text,ledger_revision_id::text FROM trading_analysis_runs
WHERE id=$1`, runID).Scan(&request.OwnerID, &request.RevisionID); err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := module.NewAnalyticsRevisionReader(r.runner)
	if err != nil {
		t.Fatal(err)
	}
	header, err := reader.Revision(r.ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	page := analyticsrevision.PageRequest{Request: request, Size: 1000}
	rows, err := reader.SourceReferences(r.ctx, page)
	if err != nil || int64(len(rows)) != header.CanonicalRecordCount {
		t.Fatal("source references", len(rows), err)
	}
	snapshotOf := map[string]string{}
	for _, row := range rows {
		snapshotOf[row.RecordID] = row.SnapshotID
	}
	inputs, err := reader.EngineInputs(r.ctx, page)
	if err != nil || int64(len(inputs)) != header.ReviewUnitCount {
		t.Fatal("engine inputs", len(inputs), err)
	}
	recordsOf := map[string][]string{}
	for _, input := range inputs {
		var row struct {
			Records []string `json:"evidenceRecordIds"`
		}
		if err := json.Unmarshal(input.JSON, &row); err != nil || len(row.Records) == 0 {
			t.Fatal("engine input", err)
		}
		recordsOf[input.ReviewUnitID] = row.Records
	}
	var manifest struct {
		ReviewUnits []struct {
			ID          string `json:"reviewUnitId"`
			Instrument  string `json:"instrumentId"`
			Direction   string `json:"direction"`
			Allocations []struct {
				ID string `json:"allocationId"`
			} `json:"allocations"`
		} `json:"reviewUnits"`
	}
	if err := json.Unmarshal(header.ManifestJSON, &manifest); err != nil || len(manifest.ReviewUnits) == 0 {
		t.Fatal("manifest", err)
	}

	units, evidence := []string{}, map[string]unitEvidence{}
	for _, unit := range manifest.ReviewUnits {
		var allocations []string
		for _, allocation := range unit.Allocations {
			allocations = append(allocations, allocation.ID)
		}
		var snapshots []string
		for _, id := range recordsOf[unit.ID] {
			snapshots = append(snapshots, snapshotOf[id])
		}
		units = append(units, unit.ID)
		evidence[unit.ID] = unitEvidence{
			instrument: unit.Instrument, direction: unit.Direction, allocations: idSet(allocations),
			records: idSet(recordsOf[unit.ID]), snapshots: idSet(snapshots),
		}
	}
	slices.Sort(units)

	return units, evidence
}

// idSet is a list of IDs as a result has it.
func idSet(ids []string) []any {
	slices.SortFunc(ids, compareUTF16)
	set := []any{}
	for _, id := range slices.Compact(ids) {
		set = append(set, id)
	}

	return set
}

func (r receiptRig) receive(t *testing.T, want error) {
	t.Helper()
	handled, err := r.publication.Receive(r.ctx)
	if !handled || !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Fatalf("receive = %v, %v; want %v", handled, err, want)
	}
}

func (r receiptRig) nothingToReceive(t *testing.T) {
	t.Helper()
	if handled, err := r.publication.Receive(r.ctx); handled || err != nil {
		t.Fatalf("receive = %v, %v; want nothing due", handled, err)
	}
}

type receiptState struct {
	trackState
	// result is empty without a stored result. rows counts everything stored of it.
	stored          string
	rows            int
	receiveFailures int
	mismatched      bool
	expires         bool
}

func (r receiptRig) received(t *testing.T, runID int64) receiptState {
	t.Helper()
	out := receiptState{trackState: r.tracked(t, runID)}
	if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE((SELECT status FROM trading_analysis_results WHERE run_id=$1),''),
(`+resultRows+`),result_failures,result_transfer_mismatched,result_expires_at IS NOT NULL
FROM trading_analysis_dispatches WHERE run_id=$1`, runID).
		Scan(&out.stored, &out.rows, &out.receiveFailures, &out.mismatched, &out.expires); err != nil {
		t.Fatal(err)
	}

	return out
}

// mustKeepNothing checks that no spool is left on the disk.
func (r receiptRig) mustKeepNothing(t *testing.T) {
	t.Helper()
	spools, err := filepath.Glob(filepath.Join(r.workspace, "data", "*", "*"))
	if err != nil || len(spools) != 0 {
		t.Fatal("left on disk:", spools, err)
	}
}

// waits reports a Run that is still to receive after a temporary failure.
func (s receiptState) waits(why string, failures int) bool {
	return s.phase == "RESULT_READY" && s.run == "RUNNING" && s.stage == "PERSISTING_RESULT" && !s.leased &&
		!s.completed && s.waiting == why && s.receiveFailures == failures && s.delay > 4 && s.stored == ""
}

func (s receiptState) failedWith(code string) bool {
	return s.phase == "TERMINAL_FAILURE" && s.run == "FAILED" && s.stage == "TERMINAL" && s.completed && !s.leased &&
		s.failure == code && !s.retryable && s.rows == 0 && s.stored == ""
}

// ARP-A04 and ARP-A06: a verified result is kept byte for byte in a sealed stage with its index rows. The Run is
// not published by that, and Compute is not asked again.
func TestAnalysisResultIsSealedAsItWasReceived(t *testing.T) {
	r := newReceiptRig(t)
	r.nothingToReceive(t)
	runID := r.submitted(t, 0)
	// More than one staging transaction of chunks.
	r.complete(t, runID, 5<<20)
	before := r.tracked(t, runID)
	r.receive(t, nil)

	got := r.received(t, runID)
	if got.stored != "SEALED" || got.phase != "RESULT_READY" || got.run != "RUNNING" || got.stage != "PERSISTING_RESULT" ||
		got.completed || got.leased || got.waiting != "" || got.receiveFailures != 0 || !got.expires ||
		got.runVersion != before.runVersion {
		t.Fatalf("sealed = %+v", got)
	}
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_acks`); n != 0 {
		t.Fatal("acknowledgements", n)
	}

	sent := r.results.results[got.job]
	var stored []byte
	var size, chunks, resultID, epoch int64
	var payloadHash, resultHash, evidenceHash, counts, digests string
	if err := r.pool.QueryRow(r.ctx, `SELECT s.result_id,s.claim_epoch,s.byte_size,s.payload_sha256,s.result_hash,
s.evidence_hash,s.counts_json,s.section_digests_json,(SELECT count(*) FROM trading_analysis_result_chunks c WHERE c.run_id=s.run_id),
(SELECT string_agg(c.content,''::bytea ORDER BY c.ordinal) FROM trading_analysis_result_chunks c WHERE c.run_id=s.run_id)
FROM trading_analysis_results s WHERE s.run_id=$1`, runID).Scan(&resultID, &epoch, &size, &payloadHash, &resultHash,
		&evidenceHash, &counts, &digests, &chunks, &stored); err != nil {
		t.Fatal(err)
	}
	wantCounts, _ := canonicaljson.Marshal(sent.descriptor["counts"])
	wantDigests, _ := canonicaljson.Marshal(sent.descriptor["sectionDigests"])
	if !bytes.Equal(stored, sent.payload) || size != int64(len(sent.payload)) || chunks != 6 || resultID <= 0 ||
		epoch != got.epoch || payloadHash != sent.descriptor["payloadSha256"] ||
		resultHash != sent.descriptor["resultHash"] || evidenceHash != sent.descriptor["evidenceHash"] ||
		counts != string(wantCounts) || digests != string(wantDigests) {
		t.Fatalf("header: size %d, %d chunks, result %d, epoch %d", size, chunks, resultID, epoch)
	}

	units, _ := r.revisionEvidence(t, runID)
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_metrics
WHERE projection_json::jsonb->>'id'=metric_id AND projection_json NOT LIKE '%metricHash%'
AND projection_json NOT LIKE '%baseline%' AND projection_json NOT LIKE '%"pairs"%'`); n != 3 {
		t.Fatal("metrics", n)
	}
	// The IDs are ASCII here, so their UTF-16BE is every byte behind a zero.
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_memberships WHERE (role='EXCLUDED')=
(exclusion_reason IS NOT NULL) AND encode(sort_key,'hex')=regexp_replace(encode(convert_to(membership_id,'UTF8'),'hex'),
'(..)','00\1','g')`); n != len(units)+2 {
		t.Fatal("memberships", n, "units", len(units))
	}
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_units WHERE classified`); n != len(units) {
		t.Fatal("units", n, "want", len(units))
	}
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_pairs
WHERE pair_json::jsonb->>'currency'=(ARRAY['BTC','USDT'])[ordinal+1] AND pair_json NOT LIKE '%baselineGroupId%'`); n != 2 {
		t.Fatal("pairs", n)
	}
	r.mustKeepNothing(t)

	// A sealed stage waits for its publication without Compute.
	r.due(t, runID)
	r.results.with(nil, nil)
	r.nothingToReceive(t)
	if calls := r.results.calls(); calls != 0 {
		t.Fatal("Compute was asked", calls, "times about a sealed result")
	}
}

func (r receiptRig) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(r.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

// ARP-A04 and ARP-A05: what a descriptor or a payload may not be closes the Run with the code of the design, and
// leaves nothing of the result.
func TestAnalysisResultThatMustNotBePublishedFailsItsRun(t *testing.T) {
	r := newReceiptRig(t)
	other := strings.Repeat("0", 64)
	// altered delivers a payload changed at one place, described truthfully.
	altered := func(old, new string) (respond, respond) {
		change := func(t []byte) []byte { return bytes.Replace(t, []byte(old), []byte(new), 1) }
		describe := func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
			payload := change(result.payload)
			sum := sha256.Sum256(payload)
			changed := maps(result.descriptor)
			changed["byteSize"], changed["payloadSha256"] = len(payload), hex.EncodeToString(sum[:])
			answer(w, http.StatusOK, changed)
			return true
		}
		return describe, func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
			deliverBytes(w, change(result.payload))
			return true
		}
	}
	served := func(contentType, encoding string) respond {
		return func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
			w.Header().Set("Content-Type", contentType)
			if encoding != "" {
				w.Header().Set("Content-Encoding", encoding)
			}
			_, _ = w.Write(result.payload)
			return true
		}
	}
	countsDescribe, countsDeliver := altered(`"findingCount":0`, `"findingCount":1`)
	schemaDescribe, schemaDeliver := altered(`"status":"COMPLETED"`, `"status":"FAILED"`)
	parseDescribe, parseDeliver := altered(`"findings":[]`, `"findings":[],"findings":[]`)

	for index, tc := range []struct {
		name              string
		describe, deliver respond
		// calls is how many requests may have been sent; one means that no payload was asked for.
		calls int
		want  string
		err   error
	}{
		{"foreign job", describing("jobId", "job-other"), nil, 1, "INTERNAL_ERROR", contract.ErrDefect},
		{"other payload", describing("payloadId", "payload-other"), nil, 1, "INTERNAL_ERROR", contract.ErrDefect},
		{"version set", describing("targetVersionSet", map[string]any{}), nil, 1, "RESULT_VERSION_PIN_MISMATCH", nil},
		{"result V1", describing("resultSchemaVersion", "TRADING_ANALYTICS_RESULT_SCHEMA_V1"), nil, 1,
			"RESULT_SCHEMA_UNSUPPORTED", nil},
		{"unknown property", describing("extra", true), nil, 1, "RESULT_SCHEMA_UNSUPPORTED", nil},
		{"encoding", describing("contentEncoding", "gzip"), nil, 1, "RESULT_CONTENT_ENCODING_UNSUPPORTED", nil},
		{"over the limit", describing("byteSize", int64(1)<<50), nil, 1, "RESULT_PAYLOAD_LIMIT_EXCEEDED", nil},
		{"expired", describing("expiresAt", "2026-01-01T00:00:00Z"), nil, 1, "RESULT_PAYLOAD_EXPIRED", nil},
		{"expired descriptor", refusing(http.StatusGone, "RESULT_PAYLOAD_EXPIRED"), nil, 1, "RESULT_PAYLOAD_EXPIRED", nil},
		{"expired payload", nil, refusing(http.StatusNotFound, "RESULT_PAYLOAD_EXPIRED"), 2, "RESULT_PAYLOAD_EXPIRED", nil},
		{"compressed payload", nil, served(resultMediaType, "gzip"), 2, "RESULT_CONTENT_ENCODING_UNSUPPORTED", nil},
		{"other media type", nil, served("application/json", ""), 2, "RESULT_SCHEMA_UNSUPPORTED", nil},
		{"broken schema", schemaDescribe, schemaDeliver, 2, "RESULT_SCHEMA_UNSUPPORTED", nil},
		{"duplicate name", parseDescribe, parseDeliver, 2, "RESULT_PAYLOAD_PARSE_FAILED", nil},
		{"counts", countsDescribe, countsDeliver, 2, "RESULT_COUNT_MISMATCH", nil},
		{"evidence hash", describing("evidenceHash", other), nil, 2, "RESULT_HASH_MISMATCH", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.results.with(nil, nil)
			runID := r.completed(t, index)
			r.results.with(tc.describe, tc.deliver)
			r.receive(t, tc.err)

			if got := r.received(t, runID); !got.failedWith(tc.want) {
				t.Fatalf("%+v, want %s", got, tc.want)
			}
			if calls := r.results.calls(); calls != tc.calls {
				t.Fatal("requests", calls, "want", tc.calls)
			}
			if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_acks`); n != 0 {
				t.Fatal("acknowledgements", n)
			}
			r.mustKeepNothing(t)
			r.nothingToReceive(t)
		})
	}
}

// ADR-108: every membership lists all of its unit's evidence and nothing else, so that the evidence of a unit is the
// same whatever the Metric and role. A result that says otherwise is hashed correctly and still not published. The
// Revision has one unit here; what a result adds of another unit is refused by the unit tests of the feature.
func TestAnalysisResultWithOtherEvidenceThanItsUnitFailsItsRun(t *testing.T) {
	r := newReceiptRig(t)
	const allocations, records, snapshots = "allocationRecordIds", "canonicalRecordIds", "sourceEvidenceSnapshotIds"
	for index, list := range []string{allocations, records, snapshots} {
		t.Run(list, func(t *testing.T) {
			altered := false
			changed := r
			// One membership is enough.
			changed.alter = func(membership map[string]any) {
				if listed := membership[list].([]any); !altered && len(listed) > 1 {
					membership[list], altered = listed[1:], true
				}
			}
			runID := changed.completed(t, index)
			if !altered {
				t.Fatal("no membership lists two")
			}
			r.receive(t, nil)
			if got := r.received(t, runID); !got.failedWith("EVIDENCE_REFERENCE_INVALID") {
				t.Fatalf("%+v", got)
			}
			if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_acks`); n != 0 {
				t.Fatal("acknowledgements", n)
			}
			r.mustKeepNothing(t)
		})
	}

	runID := r.completed(t, 3)
	r.receive(t, nil)
	r.mustBeSealed(t, runID)
}

// ARP-A05: a wrong length or hash is read once more, across claims, before it closes the Run. A payload whose
// bytes are not the announced ones is never parsed.
func TestAnalysisResultTransferIsRepeatedOnce(t *testing.T) {
	r := newReceiptRig(t)
	cut := func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
		deliverBytes(w, result.payload[:len(result.payload)-1])
		return true
	}
	flipped := func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
		// It stays JSON, but of another schema: only the hash may be the reason.
		deliverBytes(w, bytes.Replace(result.payload, []byte(`"COMPLETED"`), []byte(`"COMPLETEX"`), 1))
		return true
	}
	for index, tc := range []struct {
		name    string
		deliver respond
		want    string
	}{
		{"length", cut, "RESULT_PAYLOAD_LENGTH_MISMATCH"},
		{"hash", flipped, "RESULT_TRANSPORT_HASH_MISMATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.results.with(nil, nil)
			failing, recovering := r.completed(t, 2*index), r.completed(t, 2*index+1)
			r.park(t, recovering)
			r.results.with(nil, tc.deliver)
			r.receive(t, nil)
			if got := r.received(t, failing); !got.waits(tc.want, 1) || !got.mismatched || !got.expires {
				t.Fatalf("first mismatch = %+v", got)
			}
			r.nothingToReceive(t)
			r.due(t, failing)
			r.receive(t, nil)
			if got := r.received(t, failing); !got.failedWith(tc.want) {
				t.Fatalf("second mismatch = %+v", got)
			}

			r.due(t, recovering)
			r.receive(t, nil)
			r.results.with(nil, nil)
			r.due(t, recovering)
			r.receive(t, nil)
			if got := r.received(t, recovering); got.stored != "SEALED" || got.mismatched || got.receiveFailures != 0 {
				t.Fatalf("recovered = %+v", got)
			}
			r.mustKeepNothing(t)
		})
	}
}

// ARP-A05: what proves nothing is tried again with a stored backoff, until the payload has expired.
func TestAnalysisResultWaitsForComputeUntilThePayloadExpires(t *testing.T) {
	r := newReceiptRig(t)
	runID := r.completed(t, 0)
	cutOff := func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
		w.Header().Set("Content-Length", strconv.Itoa(len(result.payload)))
		w.Header().Set("Content-Type", resultMediaType)
		_, _ = w.Write(result.payload[:100])
		panic(http.ErrAbortHandler)
	}
	for i, tc := range []struct {
		name              string
		describe, deliver respond
		why               string
		err               error
	}{
		{"unavailable", refusing(http.StatusServiceUnavailable, "X"), nil, "RESULT_UNAVAILABLE", nil},
		{"credential", refusing(http.StatusUnauthorized, "X"), nil, "COMPUTE_ACCESS_REFUSED", contract.ErrAccessRefused},
		{"route", refusing(http.StatusNotFound, "X"), nil, "COMPUTE_ACCESS_REFUSED", contract.ErrAccessRefused},
		{"interrupted", nil, cutOff, "RESULT_UNAVAILABLE", nil},
		{"payload not found", nil, refusing(http.StatusNotFound, "PAYLOAD_NOT_FOUND"), "RESULT_UNAVAILABLE", nil},
		// The expiry is known by now, so an absent job may still come back.
		{"job not found", refusing(http.StatusNotFound, "JOB_NOT_FOUND"), nil, "RESULT_UNAVAILABLE", nil},
	} {
		r.results.with(tc.describe, tc.deliver)
		r.due(t, runID)
		r.receive(t, tc.err)
		got := r.received(t, runID)
		if want := min(float64(int(5)<<i), 300); !got.waits(tc.why, i+1) || got.delay < want || got.delay > want+1 {
			t.Fatalf("%s = %+v", tc.name, got)
		}
		r.mustKeepNothing(t)
	}

	r.exec(t, `UPDATE trading_analysis_dispatches SET result_expires_at=clock_timestamp() WHERE run_id=$1`, runID)
	r.results.with(nil, nil)
	r.due(t, runID)
	r.receive(t, nil)
	if got := r.received(t, runID); !got.failedWith("RESULT_PAYLOAD_EXPIRED") {
		t.Fatalf("expired = %+v", got)
	}
	if calls := r.results.calls(); calls != 0 {
		t.Fatal("asked for an expired payload", calls)
	}
}

// A result that cannot be judged is held for an operator and nothing of it is stored.
func TestAnalysisResultIsHeldWhenItCannotBeJudged(t *testing.T) {
	r := newReceiptRig(t)
	for index, tc := range []struct {
		name     string
		change   string
		describe respond
		why      string
		// acks is how many results Compute is told to drop.
		acks int
	}{
		{"no such job", "", refusing(http.StatusNotFound, "JOB_NOT_FOUND"), "RESULT_NOT_AVAILABLE", 0},
		{"no result", "", refusing(http.StatusConflict, "RESULT_NOT_AVAILABLE"), "RESULT_NOT_AVAILABLE", 0},
		{"another attempt", "", describing("attemptToken", "attempt-0"), "STALE_RESULT", 1},
		{"another generation", "", describing("deletionGeneration", 1), "STALE_RESULT", 0},
		{"another ledger", `UPDATE trading_analysis_runs SET ledger_content_hash=repeat('f',64) WHERE id=$1`, nil,
			"STORED_STATE_MISMATCH", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.results.with(nil, nil)
			runID := r.completed(t, index)
			if tc.change != "" {
				r.exec(t, tc.change, runID)
			}
			r.results.with(tc.describe, nil)
			r.receive(t, contract.ErrHeld)
			got := r.received(t, runID)
			if got.phase != "POLL_HELD" || got.run != "RUNNING" || got.waiting != tc.why || got.leased || got.rows != tc.acks || got.stored != "" {
				t.Fatalf("held = %+v", got)
			}
			r.nothingToReceive(t)
		})
	}
}

// ARP-A06: whichever COMMIT of a receipt is lost, before or after the server ran it, the next claim ends with the
// same sealed result. What the lost attempt had staged is replaced, not added to.
func TestAnalysisResultSurvivesEveryLostCommit(t *testing.T) {
	for name, mode := range map[string]int32{
		"not sent": testpostgres.CommitNotSent, "answer lost": testpostgres.CommitResponseHidden,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReceiptRig(t)
			partial, number := 0, 1
			for ; ; number++ {
				runID := r.completed(t, number)
				receiver, fault := r.losingReceiver(t, number, mode)
				handled, err := receiver.Receive(r.ctx)
				if !handled || err != nil && !errors.Is(err, contract.ErrUnavailable) {
					t.Fatal("commit", number, handled, err)
				}

				before := r.received(t, runID)
				if before.run != "RUNNING" || before.phase != "RESULT_READY" {
					t.Fatalf("commit %d = %+v", number, before)
				}
				if before.stored == "STAGING" {
					partial++
				}
				if before.stored != "SEALED" {
					r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp(),
lease_until=CASE WHEN lease_nonce IS NULL THEN NULL ELSE clock_timestamp() END WHERE run_id=$1`, runID)
					r.receive(t, nil)
				}
				r.mustBeSealed(t, runID)
				r.mustKeepNothing(t)
				r.nothingToReceive(t)
				if !fault() {
					break
				}
			}
			if partial < 3 {
				t.Fatal("only", partial, "commits left a partial stage;", number, "were tried")
			}
		})
	}
}

// A transaction stores at most 2000 pairs, and the places of the next one go on where it ended.
func TestAnalysisResultKeepsThePlacesOfManyPairs(t *testing.T) {
	r := newReceiptRig(t)
	r.morePairs = 4001
	runID := r.completed(t, 0)
	r.receive(t, nil)
	if got := r.received(t, runID); got.stored != "SEALED" {
		t.Fatalf("received = %+v", got)
	}
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_pairs WHERE pair_json::jsonb->>'currency'=CASE ordinal
WHEN 4001 THEN 'BTC' WHEN 4002 THEN 'USDT' ELSE 'A'||lpad(ordinal::text,6,'0') END`); n != 4003 {
		t.Fatal("pairs in their place", n)
	}
	if n := r.count(t, `SELECT count(DISTINCT xmin::text) FROM trading_analysis_result_pairs`); n != 3 {
		t.Fatal("pairs were stored in", n, "transactions")
	}
}

func (r receiptRig) mustBeSealed(t *testing.T, runID int64) {
	t.Helper()
	got := r.received(t, runID)
	units, _ := r.revisionEvidence(t, runID)
	// One header, one chunk, three metrics, the units, their memberships with the excluded and the baseline one,
	// and two pairs.
	if got.stored != "SEALED" || got.leased || got.rows != 1+1+3+len(units)+len(units)+2+2 {
		t.Fatalf("sealed = %+v with %d units", got, len(units))
	}
	var stored []byte
	if err := r.pool.QueryRow(r.ctx, `SELECT string_agg(content,''::bytea ORDER BY ordinal)
FROM trading_analysis_result_chunks WHERE run_id=$1`, runID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, r.results.results[got.job].payload) {
		t.Fatal("the stored payload differs")
	}
}

// ARP-A06: two Workers take one result once. The one whose lease ran out writes nothing over the other's stage.
func TestAnalysisResultLateReceiverWritesNothing(t *testing.T) {
	r := newReceiptRig(t)
	other := r.receiver(t, r.other, r.secondRunner(t))
	runID := r.completed(t, 0)
	arrived, proceed := make(chan struct{}), make(chan struct{})
	r.results.with(nil, func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
		close(arrived)
		<-proceed
		deliverBytes(w, result.payload)
		return true
	})
	late := make(chan error, 1)
	go func() {
		_, err := r.publication.Receive(r.ctx)
		late <- err
	}()
	<-arrived
	if handled, err := other.Receive(r.ctx); handled || err != nil {
		t.Fatal("a leased result was claimed again", handled, err)
	}

	r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
	r.results.with(nil, nil)
	if handled, err := other.Receive(r.ctx); !handled || err != nil {
		t.Fatal("reclaim", handled, err)
	}
	sealed := r.received(t, runID)
	r.mustBeSealed(t, runID)

	close(proceed)
	if err := <-late; err != nil {
		t.Fatal(err)
	}
	if got := r.received(t, runID); got != sealed {
		t.Fatalf("the late receiver wrote %+v over %+v", got, sealed)
	}
	r.mustKeepNothing(t)

	// A lease that ran out is not taken back, even when nobody else claimed the result.
	alone := r.completed(t, 1)
	r.results.with(nil, func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
		r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, alone)
		deliverBytes(w, result.payload)
		return true
	})
	r.receive(t, nil)
	if got := r.received(t, alone); got.rows != 0 || !got.leased || got.receiveFailures != 0 || got.run != "RUNNING" {
		t.Fatalf("after an expired lease = %+v", got)
	}
}

// ARP-A06: a deletion that is admitted while the payload arrives or between two staging transactions ends the
// receipt. After it nothing of the result comes back.
func TestAnalysisResultStagingYieldsToADeletion(t *testing.T) {
	for _, point := range []string{"download", "staging"} {
		t.Run(point, func(t *testing.T) {
			sent := newSentRig(t, 9223372036854775806)
			sent.sendAll(t)
			r := receiptOn(t, trackingOn(t, sent.s))
			for _, name := range []string{"first", "third"} {
				r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'
WHERE run_id=$1`, sent.runs[name].ID)
			}
			runID := sent.runs["second"].ID
			r.complete(t, runID, 5<<20)

			admit := func() {
				if err := sent.admitSessionDeletion(t, sent.second); err != nil {
					t.Error("admit Session deletion:", err)
				}
			}
			if point == "download" {
				r.results.with(nil, func(w http.ResponseWriter, _ *http.Request, result computeResult) bool {
					admit()
					deliverBytes(w, result.payload)
					return true
				})
				r.receive(t, nil)
			} else {
				// The deletion queues behind a staging transaction that already wrote, and goes before the next one.
				r.ddl(t, `CREATE TABLE written_later (membership_id text);
CREATE FUNCTION note_membership() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN INSERT INTO written_later VALUES (NEW.membership_id); RETURN NEW; END $$;
CREATE TRIGGER note_membership AFTER INSERT ON trading_analysis_result_memberships
FOR EACH ROW EXECUTE FUNCTION note_membership();`)
				holder, release := r.pauseAfterInsert(t, "trading_analysis_result_metrics")
				received, admittedDeletion := make(chan error, 1), make(chan struct{})
				go func() {
					_, err := r.publication.Receive(r.ctx)
					received <- err
				}()
				r.mustQueue(t, holder, 1)
				go func() {
					defer close(admittedDeletion)
					admit()
				}()
				r.mustQueue(t, holder, 2)
				release()
				<-admittedDeletion
				if err := <-received; err != nil {
					t.Fatal(err)
				}
				if n := r.count(t, `SELECT count(*) FROM written_later`); n != 0 {
					t.Fatal(n, "memberships were written after the deletion was admitted")
				}
			}

			got := r.received(t, runID)
			if got.phase != "OBSOLETE" || got.run != "RUNNING" || got.stored != "" || got.leased {
				t.Fatalf("after the deletion = %+v", got)
			}
			// The descriptor was read, so Compute is told to drop the result. Nothing else is stored.
			if ack := r.ack(t, runID); got.rows != 1 || ack.disposition != "DISCARDED_STALE" ||
				ack.body["staleReason"] != "DELETED_GENERATION" {
				t.Fatalf("%d rows, acknowledgement %+v", got.rows, ack)
			}
			r.mustKeepNothing(t)
			r.nothingToReceive(t)

			sent.finishDeletion(t, sessionRequestID, func() tick {
				return deletionTick(t, sent.analysisRig, "Session", sent.effects(t, 5*time.Second))
			}, nil)
			if n := r.count(t, resultRows, runID); n != 0 {
				t.Fatal("rows after the deletion", n)
			}
			if entries, err := os.ReadDir(filepath.Join(r.workspace, "data")); err != nil || len(entries) != 0 {
				t.Fatal("workspace", entries, err)
			}
		})
	}
}

// ARP-A06: a sealed or a partly staged result is removed by the deletion of its Session.
func TestAnalysisDeletionRemovesASealedResult(t *testing.T) {
	sent := newSentRig(t, 9223372036854775806)
	sent.sendAll(t)
	r := receiptOn(t, trackingOn(t, sent.s))
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'`)
	runID := sent.runs["second"].ID
	r.complete(t, runID, 0)
	r.receive(t, nil)
	if got := r.received(t, runID); got.stored != "SEALED" || got.rows < 5 {
		t.Fatalf("sealed = %+v", got)
	}

	if err := sent.admitSessionDeletion(t, sent.second); err != nil {
		t.Fatal(err)
	}
	sent.finishDeletion(t, sessionRequestID, func() tick {
		return deletionTick(t, sent.analysisRig, "Session", sent.effects(t, 5*time.Second))
	}, nil)
	if n := r.count(t, resultRows, runID); n != 0 {
		t.Fatal("rows after the deletion", n)
	}
}

// losingReceiver composes an instance whose numbered COMMIT is lost.
func (r receiptRig) losingReceiver(t *testing.T, number int, mode int32) (*publication.Publication, func() bool) {
	t.Helper()
	var wire *testpostgres.CommitWire
	var fault *testpostgres.CommitFaultConn
	commits := 0
	config := r.pool.Config()
	config.ConnConfig.Tracer = queryStarted(func(sql string) {
		if sql == "commit" {
			if commits++; commits == number {
				fault = wire.Arm(mode, nil)
			}
		}
	})
	wire = testpostgres.OpenCommitWire(t, r.ctx, config)
	runner, err := database.NewRunner(wire.Pool, database.Options{
		CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {},
	})
	if err != nil {
		t.Fatal(err)
	}

	return r.receiver(t, wire.Pool, runner), func() bool { return fault != nil && fault.Triggered() }
}

// overlay sets the values of from in to.
func overlay(to, from map[string]any) {
	for name, value := range from {
		to[name] = value
	}
}
