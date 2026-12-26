package importcreate_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	analysisprep "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// D9 unit U3: claim, lease and the create of the Analytics job. The acceptance criteria are AIW-A14 to
// AIW-A22 of the design.

const computeCredential = "test-internal-key"

type analyticsCall struct {
	key, credential string
	body            map[string]any
	raw             []byte
}

// fakeAnalytics keeps one job per Idempotency-Key, the way the contract describes.
type fakeAnalytics struct {
	computeRoutes
	mu    sync.Mutex
	calls []analyticsCall
	jobs  map[string]map[string]any
	// reply may answer instead of the default by returning true.
	reply func(http.ResponseWriter, analyticsCall) bool
	// The deletion operation: its calls, the Runs it tombstoned and a replacement of its default reply.
	deletions  []computeDeletion
	tombstones map[string]bool
	erase      func(http.ResponseWriter, computeDeletion) bool
	// The status operation: the job IDs asked for and a replacement of its default reply.
	asked   []string
	observe func(http.ResponseWriter, *http.Request, map[string]any) bool
	// The grant update and cancellation operations: their calls, the first receipt of each update key and a
	// replacement of each default reply.
	updates  []jobCall
	receipts map[string]grantReceipt
	renew    func(http.ResponseWriter, jobCall) bool
	cancels  []jobCall
	stop     func(http.ResponseWriter, jobCall) bool
}

func (f *fakeAnalytics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.refuses(w, r) {
		return
	}
	if r.Method == http.MethodPut {
		f.serveDeletion(w, r)
		return
	}
	if r.Method == http.MethodGet {
		f.serveStatus(w, r)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	call := analyticsCall{
		key: r.Header.Get("Idempotency-Key"), credential: r.Header.Get("X-Internal-Api-Key"), raw: raw,
	}
	if r.Method == http.MethodPost && f.serveJob(w, r.URL.Path, call) {
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/trading-review/analytics-jobs" ||
		json.Unmarshal(raw, &call.body) != nil {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	reply := f.reply
	f.mu.Unlock()
	if reply != nil && reply(w, call) {
		return
	}

	if f.tombstoned(call.body["coreAnalysisRunId"]) {
		refuse(http.StatusConflict, "RUN_DELETED")(w, call)
		return
	}
	if job, stored := f.job(call.key); stored {
		answer(w, http.StatusOK, statusOf(job, "PENDING"))
		return
	}
	answer(w, http.StatusAccepted, f.store(call))
}

// store creates the job of the call and returns its acceptance.
func (f *fakeAnalytics) store(call analyticsCall) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	body := call.body
	f.jobs[call.key] = map[string]any{
		"jobId": "job-" + call.key, "coreLogicalJobId": body["coreLogicalJobId"],
		"coreAnalysisRunId": body["coreAnalysisRunId"], "kind": "ANALYTICS", "status": "PENDING",
		"createdAt": "2026-12-24T01:02:03.456789+00:00", "attempt": 1, "attemptToken": body["attemptToken"],
		"deletionGeneration": body["deletionGeneration"], "grantRevision": 0,
		"expectedInputHash":             body["expectedInputHash"],
		"inputHashSpecificationVersion": body["inputHashSpecificationVersion"],
		"analysisConfigHash":            body["analysisConfigHash"], "targetVersionSet": body["targetVersionSet"],
		"retryPolicyVersion": body["retryPolicyVersion"], "resultDeliveryPolicy": body["resultDeliveryPolicy"],
		"retryCutoffAt": "2026-12-25T01:02:03.456789+00:00", "retryAvailable": false,
	}

	return maps(f.jobs[call.key])
}

func (f *fakeAnalytics) job(key string) (map[string]any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, stored := f.jobs[key]

	return maps(job), stored
}

func (f *fakeAnalytics) jobCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.jobs)
}

func (f *fakeAnalytics) sent() []analyticsCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

func (f *fakeAnalytics) answerWith(reply func(http.ResponseWriter, analyticsCall) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = reply
}

func statusOf(job map[string]any, status string) map[string]any {
	out := maps(job)
	out["status"] = status

	return out
}

func answer(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// refuse answers like Compute's error envelope.
func refuse(status int, code string) func(http.ResponseWriter, analyticsCall) bool {
	return func(w http.ResponseWriter, _ analyticsCall) bool {
		answer(w, status, map[string]any{"code": code, "message": code, "traceId": "trace", "retryable": false})
		return true
	}
}

func noRoom(retryAfter string) func(http.ResponseWriter, analyticsCall) bool {
	return func(w http.ResponseWriter, call analyticsCall) bool {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		return refuse(http.StatusServiceUnavailable, "TRADING_REVIEW_CAPACITY_EXCEEDED")(w, call)
	}
}

// disconnect closes the connection without an answer.
func disconnect(w http.ResponseWriter, _ analyticsCall) bool {
	connection, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		_ = connection.Close()
	}

	return true
}

type submissionRig struct {
	preparationRig
	preparation *analysisprep.Preparation
	grants      *analysisprep.Grants
	compute     *fakeAnalytics
	server      *httptest.Server
	settings    bootstrap.AnalysisSubmissionSettings
	stages      *submission.Submission
}

func newSubmissionRig(t *testing.T) submissionRig {
	t.Helper()

	return submissionOn(t, newPreparationRig(t))
}

// submissionOn composes the three capabilities the way bootstrap does, over a test TLS Compute.
func submissionOn(t *testing.T, r preparationRig) submissionRig {
	t.Helper()
	s := submissionRig{
		preparationRig: r, preparation: r.composed(t, 0),
		compute: &fakeAnalytics{jobs: map[string]map[string]any{}},
	}

	secretFile := filepath.Join(t.TempDir(), "input.secret")
	if err := os.WriteFile(secretFile, sharedGrantSecret, 0o600); err != nil {
		t.Fatal(err)
	}
	grants, err := bootstrap.NewAnalysisInputGrants(r.pool, r.runner, bootstrap.AnalysisInputGrantSettings{
		Root: r.root, KeyFile: r.keyFile, KeyVersion: "input-v1", SecretFile: secretFile,
		BaseURL: "https://trading.internal", MaxConcurrent: 4, DownloadTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(grants.Close)
	s.grants = grants

	s.server = httptest.NewTLSServer(s.compute)
	t.Cleanup(s.server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.server.Certificate())
	s.settings = bootstrap.AnalysisSubmissionSettings{
		ComputeOrigin: s.server.URL, ComputeRootCAs: roots, RequestTimeout: 5 * time.Second,
		Credential: func(context.Context) (string, error) { return computeCredential, nil },
	}
	s.stages = s.instance(t, r.pool, r.runner)

	return s
}

// instance is one more Worker over the same database, files and Compute.
func (s submissionRig) instance(t *testing.T, pool *pgxpool.Pool, runner *database.Runner) *submission.Submission {
	t.Helper()
	stages, err := bootstrap.NewAnalysisSubmission(pool, runner, s.preparation, s.grants, s.settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stages.Close)

	return stages
}

func (s submissionRig) secondRunner(t *testing.T) *database.Runner {
	t.Helper()
	runner, err := database.NewRunner(s.other, database.Options{
		CleanupTimeout: 3 * time.Second, ObserveCleanup: func(err error) { t.Error("cleanup:", err) },
	})
	if err != nil {
		t.Fatal(err)
	}

	return runner
}

// run admits one Run of the Revision. Each index is another analysis period, so another logical execution.
func (s submissionRig) run(t *testing.T, index int) int64 {
	t.Helper()
	day := time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, index)

	return s.admitted(t, fmt.Sprintf("run-%d", index), day.Format(time.DateOnly)).ID
}

func mustTick(t *testing.T, ctx context.Context, tick contract.Tick, handled bool) {
	t.Helper()
	got, err := tick(ctx)
	if err != nil || got != handled {
		t.Fatalf("tick = %v, %v; want %v", got, err, handled)
	}
}

// ready admits a Run and binds its input files through the preparation stage.
func (s submissionRig) ready(t *testing.T, index int) int64 {
	t.Helper()
	runID := s.run(t, index)
	mustTick(t, s.ctx, s.stages.Prepare, true)
	if got := s.state(t, runID); got.phase != "SUBMIT_READY" {
		t.Fatalf("prepared = %+v", got)
	}

	return runID
}

func (s submissionRig) submit(t *testing.T, want error) {
	t.Helper()
	handled, err := s.stages.Submit(s.ctx)
	if !handled || !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Fatalf("submit = %v, %v; want %v", handled, err, want)
	}
}

type submissionState struct {
	phase, run, stage, failure, waiting, job, token, key string
	retryable, fenced, leased, completed                 bool
	epoch, prepareFailures, createFailures, resends      int
	jobAttempt, grantRevision                            int
	// delay is how long after its last write the Dispatch is due, in seconds.
	delay float64
}

func (s submissionRig) state(t *testing.T, runID int64) submissionState {
	t.Helper()
	var out submissionState
	if err := s.pool.QueryRow(s.ctx, `
SELECT d.status,r.status,r.progress_stage,COALESCE(r.failure_code,''),COALESCE(d.last_failure_code,''),
  COALESCE(d.job_id,''),COALESCE(d.attempt_token,''),COALESCE(d.compute_key,''),
  COALESCE(r.failure_retryable,false),d.create_started_at IS NOT NULL,d.lease_nonce IS NOT NULL,
  r.completed_at IS NOT NULL,d.claim_epoch,d.prepare_failures,d.create_failures,d.unknown_resends,
  COALESCE(d.job_attempt,0),COALESCE(d.grant_revision,0),
  extract(epoch FROM d.next_attempt_at-d.updated_at)
FROM trading_analysis_dispatches d JOIN trading_analysis_runs r ON r.id=d.run_id WHERE d.run_id=$1`, runID).
		Scan(&out.phase, &out.run, &out.stage, &out.failure, &out.waiting, &out.job, &out.token, &out.key,
			&out.retryable, &out.fenced, &out.leased, &out.completed, &out.epoch, &out.prepareFailures,
			&out.createFailures, &out.resends, &out.jobAttempt, &out.grantRevision, &out.delay); err != nil {
		t.Fatal(err)
	}

	return out
}

// due makes the Dispatch claimable now, as if its backoff had passed.
func (s submissionRig) due(t *testing.T, runID int64) {
	t.Helper()
	s.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp() WHERE run_id=$1`, runID)
}

// park keeps a Dispatch out of the way of later ticks.
func (s submissionRig) park(t *testing.T, runID int64) {
	t.Helper()
	s.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day',
lease_nonce=NULL,lease_until=NULL WHERE run_id=$1`, runID)
}

func (s submissionRig) passDeadline(t *testing.T, runID int64) {
	t.Helper()
	s.exec(t, `UPDATE trading_analysis_runs SET preparation_deadline_at=created_at+interval '1 millisecond'
WHERE id=$1`, runID)
}

// redeem fetches one file of a sent create through the redemption handler.
func (s submissionRig) redeem(t *testing.T, call analyticsCall, role string) int {
	t.Helper()
	reference := call.body[role].(map[string]any)
	response := getGrant(t, s.grants.Redemption, http.MethodGet, grantPath(t, reference["accessUri"].(string)))
	if response.Code == http.StatusOK && float64(response.Body.Len()) != reference["byteSize"] {
		t.Fatal(role, "bytes", response.Body.Len(), reference["byteSize"])
	}

	return response.Code
}

func sortedKeys(body map[string]any) []string {
	keys := make([]string, 0, len(body))
	for key := range body {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	return keys
}

// stable is a create body without what a resend issues anew.
func stable(t *testing.T, call analyticsCall) string {
	t.Helper()
	body := maps(call.body)
	for _, role := range []string{ledgerFile, manifestFile} {
		reference := maps(body[role].(map[string]any))
		delete(reference, "accessUri")
		delete(reference, "expiresAt")
		body[role] = reference
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return string(encoded)
}

// holdFirst runs reply for the first create only, and wait inside it stops that request until release. A failed
// test releases it too, so that the server can close.
func (s submissionRig) holdFirst(t *testing.T, reply func(w http.ResponseWriter, call analyticsCall, wait func()) bool) (
	<-chan struct{}, func()) {
	t.Helper()
	arrived, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	t.Cleanup(release)
	var taken atomic.Bool
	s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
		if !taken.CompareAndSwap(false, true) {
			return false
		}

		return reply(w, call, func() {
			close(arrived)
			<-proceed
		})
	})

	return arrived, release
}

// The first tick binds the input, the second sends one create whose grants work while Compute handles it, and
// the confirmed job makes the Run RUNNING.
func TestAnalysisSubmissionTakesARunToRunning(t *testing.T) {
	s := newSubmissionRig(t)
	mustTick(t, s.ctx, s.stages.Submit, false)
	mustTick(t, s.ctx, s.stages.Prepare, false)

	runID := s.run(t, 0)
	mustTick(t, s.ctx, s.stages.Submit, false)
	mustTick(t, s.ctx, s.stages.Prepare, true)
	if got := s.state(t, runID); got.phase != "SUBMIT_READY" || got.run != "PENDING" || got.stage != "QUEUED" ||
		got.fenced || got.leased || got.epoch != 1 || got.token != "" {
		t.Fatalf("prepared = %+v", got)
	}
	var bindingEpoch int
	if err := s.pool.QueryRow(s.ctx, `SELECT claim_epoch FROM trading_analysis_input_bindings WHERE run_id=$1`,
		runID).Scan(&bindingEpoch); err != nil || bindingEpoch != 1 {
		t.Fatal("binding claim", bindingEpoch, err)
	}
	mustTick(t, s.ctx, s.stages.Prepare, false)

	redeemed := make(chan int, 2)
	s.compute.answerWith(func(_ http.ResponseWriter, call analyticsCall) bool {
		// The send fence and the Dispatch are committed before the call, so the grants already work.
		redeemed <- s.redeem(t, call, ledgerFile)
		redeemed <- s.redeem(t, call, manifestFile)
		return false
	})
	s.submit(t, nil)
	if first, second := <-redeemed, <-redeemed; first != http.StatusOK || second != http.StatusOK {
		t.Fatal("inputs", first, second)
	}

	got := s.state(t, runID)
	id := strconv.FormatInt(runID, 10)
	if got.phase != "SUBMITTED" || got.run != "RUNNING" || got.stage != "DISPATCHING" || !got.fenced || got.leased ||
		got.key != "trading-analysis-run-"+id || got.job != "job-"+got.key || got.jobAttempt != 1 ||
		got.grantRevision != 0 || got.delay != 0 || got.failure != "" || got.completed || got.epoch != 2 {
		t.Fatalf("submitted = %+v", got)
	}
	s.assertCreate(t, runID, got.token)
	// Opt-in, like the input reader check: the body goes through the checks of a Compute checkout.
	if source := os.Getenv("TRADING_REVIEW_TEST_COMPUTE_SRC"); source != "" {
		validateWithCompute(t, source, computeCreateCheck, s.compute.sent()[0].raw)
	} else {
		t.Log("Compute create validation not run: TRADING_REVIEW_TEST_COMPUTE_SRC is not set")
	}
	mustTick(t, s.ctx, s.stages.Submit, false)
	mustTick(t, s.ctx, s.stages.Prepare, false)
}

// computeCreateCheck is what the create route of Compute does before it stores a job.
const computeCreateCheck = `
import sys
sys.path.insert(0, sys.argv[1])
from refinvest.api.schemas.trading_analytics_jobs import CreateAnalyticsJobTransport
from refinvest.contracts.analytics.identity import require_supported_version_set, validate_create_identity
body = CreateAnalyticsJobTransport.model_validate_json(sys.stdin.buffer.read()).model_dump(mode="json", by_alias=True)
validate_create_identity(body)
require_supported_version_set(body["targetVersionSet"], body["targetVersionSet"]["implementationDigest"])
print("accepted")
`

func validateWithCompute(t *testing.T, source, check string, body []byte) {
	t.Helper()
	python := exec.CommandContext(t.Context(), "python", "-B", "-c", check, source)
	python.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	python.Stdin = bytes.NewReader(body)
	python.Dir = t.TempDir()
	output, err := python.CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "accepted" {
		t.Fatalf("Compute checks: %v\n%s", err, output)
	}
}

// assertCreate compares the sent body with the contract's fields and the pinned values of the Run.
func (s submissionRig) assertCreate(t *testing.T, runID int64, token string) {
	t.Helper()
	calls := s.compute.sent()
	if len(calls) != 1 || calls[0].credential != computeCredential {
		t.Fatal("calls", len(calls))
	}
	body := calls[0].body
	want := []string{"analysisConfig", "analysisConfigHash", "attemptToken", "capabilitySnapshot",
		"coreAnalysisRunId", "coreLogicalJobId", "deletionGeneration", "expectedInputHash", "inputHashSpecificationVersion",
		"inputIdentity", "ledgerRevisionContent", "ledgerRevisionId", "reconciliationManifest", "resultDeliveryPolicy",
		"resultHashSpecificationVersion", "resultSchemaVersion", "retryPolicyVersion", "targetVersionSet"}
	if got := sortedKeys(body); !slices.Equal(got, want) {
		t.Fatal("fields", got)
	}
	var revision, configHash, inputHash, identity string
	if err := s.pool.QueryRow(s.ctx, `
SELECT r.ledger_revision_id::text,r.analysis_config_hash,b.analysis_input_hash,b.input_identity_json
FROM trading_analysis_runs r JOIN trading_analysis_input_bindings b ON b.run_id=r.id WHERE r.id=$1`, runID).
		Scan(&revision, &configHash, &inputHash, &identity); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(runID, 10)
	var pinned map[string]any
	if err := json.Unmarshal([]byte(identity), &pinned); err != nil {
		t.Fatal(err)
	}
	sentIdentity, _ := json.Marshal(body["inputIdentity"])
	pinnedIdentity, _ := json.Marshal(pinned)
	delivery, _ := json.Marshal(body["resultDeliveryPolicy"])
	if body["coreAnalysisRunId"] != id || body["coreLogicalJobId"] != id || body["ledgerRevisionId"] != revision ||
		body["analysisConfigHash"] != configHash || body["expectedInputHash"] != inputHash ||
		string(sentIdentity) != string(pinnedIdentity) || body["deletionGeneration"] != float64(0) ||
		body["attemptToken"] != token || token == "" ||
		body["inputHashSpecificationVersion"] != "TRADING_ANALYTICS_INPUT_HASH_V1" ||
		body["resultSchemaVersion"] != "TRADING_ANALYTICS_RESULT_SCHEMA_V2" ||
		body["resultHashSpecificationVersion"] != "TRADING_ANALYTICS_RESULT_HASH_V2" ||
		body["retryPolicyVersion"] != "ANALYTICS_RETRY_V1" ||
		string(delivery) != `{"maxPayloadBytes":104857600,"policyVersion":"ANALYTICS_RESULT_DELIVERY_V1","transportMode":"SINGLE_RESOURCE"}` {
		t.Fatalf("create %v", body)
	}
}

// AIW-A14: each phase has its own claim, and two instances ticking at once handle one Run once.
func TestAnalysisSubmissionClaimsEachRunOnce(t *testing.T) {
	s := newSubmissionRig(t)
	other := s.instance(t, s.other, s.secondRunner(t))

	runID := s.run(t, 0)
	holder, release := s.pauseAfterInsert(t, "trading_analysis_input_bindings")
	preparing := make(chan error, 1)
	go func() {
		handled, err := s.stages.Prepare(s.ctx)
		if err == nil && !handled {
			err = errors.New("nothing prepared")
		}
		preparing <- err
	}()
	s.mustQueue(t, holder, 1)
	// The first instance holds the lease, so the other finds nothing to claim in either phase.
	mustTick(t, s.ctx, other.Prepare, false)
	mustTick(t, s.ctx, other.Submit, false)
	release()
	if err := <-preparing; err != nil {
		t.Fatal(err)
	}

	arrived, proceed := s.holdFirst(t, func(_ http.ResponseWriter, _ analyticsCall, wait func()) bool {
		wait()
		return false
	})
	sending := make(chan error, 1)
	go func() {
		_, err := s.stages.Submit(s.ctx)
		sending <- err
	}()
	<-arrived
	mustTick(t, s.ctx, other.Submit, false)
	mustTick(t, s.ctx, other.Prepare, false)
	proceed()
	if err := <-sending; err != nil {
		t.Fatal(err)
	}
	s.compute.answerWith(nil)
	if got := s.state(t, runID); got.phase != "SUBMITTED" || got.epoch != 2 || len(s.compute.sent()) != 1 {
		t.Fatalf("after two instances = %+v", got)
	}

	// Several due Runs and both instances at once: every Run is prepared, sent and confirmed exactly once.
	runs := []int64{s.run(t, 1), s.run(t, 2), s.run(t, 3), s.run(t, 4)}
	drain(t, s.ctx, []contract.Tick{s.stages.Prepare, other.Prepare})
	drain(t, s.ctx, []contract.Tick{s.stages.Submit, other.Submit})
	keys := map[string]int{}
	for _, call := range s.compute.sent() {
		keys[call.key]++
	}
	for _, id := range runs {
		got := s.state(t, id)
		if got.phase != "SUBMITTED" || got.run != "RUNNING" || got.epoch != 2 || keys[got.key] != 1 {
			t.Fatalf("run %d = %+v, sent %d", id, got, keys[got.key])
		}
	}
}

// drain ticks every instance from its own goroutine until it finds nothing.
func drain(t *testing.T, ctx context.Context, ticks []contract.Tick) {
	t.Helper()
	var group sync.WaitGroup
	failures := make(chan error, len(ticks))
	for _, tick := range ticks {
		group.Go(func() {
			for {
				handled, err := tick(ctx)
				if err != nil {
					failures <- err
					return
				}
				if !handled {
					return
				}
			}
		})
	}
	group.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
}

// AIW-A15: a reclaim after the lease changes only the claim, and the earlier claim cannot store its result.
func TestAnalysisSubmissionRefusesAStaleClaim(t *testing.T) {
	s := newSubmissionRig(t)
	other := s.instance(t, s.other, s.secondRunner(t))
	runID := s.ready(t, 0)

	arrived, proceed := s.holdFirst(t, func(w http.ResponseWriter, call analyticsCall, wait func()) bool {
		accepted := s.compute.store(call)
		wait()
		// What the first claim hears is not what may be stored: its lease is gone.
		answer(w, http.StatusAccepted, accepted)
		return true
	})
	stale := make(chan error, 1)
	go func() {
		_, err := s.stages.Submit(s.ctx)
		stale <- err
	}()
	<-arrived
	before := s.state(t, runID)
	s.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)

	mustTick(t, s.ctx, other.Submit, true)
	reclaimed := s.state(t, runID)
	if reclaimed.phase != "SUBMITTED" || reclaimed.epoch != before.epoch+1 || reclaimed.token != before.token ||
		reclaimed.key != before.key || reclaimed.jobAttempt != 1 || reclaimed.resends != 1 {
		t.Fatalf("reclaimed %+v after %+v", reclaimed, before)
	}
	proceed()
	if err := <-stale; err != nil {
		t.Fatal(err)
	}
	if got := s.state(t, runID); got != reclaimed {
		t.Fatalf("the stale claim wrote %+v over %+v", got, reclaimed)
	}

	// A lease that ran out is not taken back even when nobody else claimed the Run.
	second := s.ready(t, 1)
	s.compute.answerWith(func(http.ResponseWriter, analyticsCall) bool {
		s.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, second)
		return false
	})
	s.submit(t, nil)
	if got := s.state(t, second); got.phase != "CREATE_UNKNOWN" || got.run != "PENDING" || got.job != "" {
		t.Fatalf("expired lease = %+v", got)
	}
	s.compute.answerWith(nil)
	s.submit(t, nil)
	if got := s.state(t, second); got.phase != "SUBMITTED" || got.resends != 1 || s.compute.jobCount() != 2 {
		t.Fatalf("resent = %+v", got)
	}

	// A preparation under another claim writes no binding.
	third := s.run(t, 2)
	claim := unclaimed(third)
	claim.Epoch, claim.Nonce = 7, "00000000-0000-4000-8000-000000000001"
	result, err := s.preparation.Prepare(s.ctx, claim)
	if err != nil || result.State != "OBSOLETE" {
		t.Fatalf("foreign claim = %+v, %v", result, err)
	}
	s.mustHaveRows(t, 2, 2)
}

type responseRow struct {
	name  string
	reply func(http.ResponseWriter, analyticsCall) bool
	want  func(submissionState) bool
	err   error
}

// responseRows are the rows of the D9-3 table for a first send, which has no earlier unknown outcome.
func responseRows(s submissionRig) []responseRow {
	submitted := func(got submissionState) bool {
		return got.phase == "SUBMITTED" && got.run == "RUNNING" && got.job == "job-"+got.key && got.fenced &&
			got.waiting == "" && got.failure == ""
	}
	unknown := func(got submissionState) bool {
		return got.phase == "CREATE_UNKNOWN" && got.run == "PENDING" && got.stage == "DISPATCHING" && got.fenced &&
			got.job == "" && got.resends == 0 && got.delay >= 5 && got.delay <= 5.25 &&
			got.waiting == "CREATE_OUTCOME_UNKNOWN"
	}
	requeued := func(waiting string, seconds float64) func(submissionState) bool {
		return func(got submissionState) bool {
			return got.phase == "SUBMIT_READY" && got.run == "PENDING" && !got.fenced && got.createFailures == 1 &&
				got.delay >= seconds && got.delay <= seconds+0.25 && got.waiting == waiting
		}
	}
	failed := func(code string) func(submissionState) bool {
		return func(got submissionState) bool {
			return got.phase == "TERMINAL_FAILURE" && got.run == "FAILED" && got.stage == "TERMINAL" &&
				got.failure == code && !got.retryable && got.completed && !got.fenced && got.waiting == code
		}
	}
	replay := func(status string, change func(map[string]any)) func(http.ResponseWriter, analyticsCall) bool {
		return func(w http.ResponseWriter, call analyticsCall) bool {
			s.compute.store(call)
			job, _ := s.compute.job(call.key)
			if change != nil {
				change(job)
			}
			answer(w, http.StatusOK, statusOf(job, status))
			return true
		}
	}
	mismatch := func(field string, value any) func(http.ResponseWriter, analyticsCall) bool {
		return func(w http.ResponseWriter, call analyticsCall) bool {
			accepted := s.compute.store(call)
			accepted[field] = value
			answer(w, http.StatusAccepted, accepted)
			return true
		}
	}
	raw := func(status int, contentType, body string) func(http.ResponseWriter, analyticsCall) bool {
		return func(w http.ResponseWriter, _ analyticsCall) bool {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return true
		}
	}

	return []responseRow{
		{name: "200 running", reply: replay("RUNNING", nil), want: submitted},
		{name: "200 failed", reply: replay("FAILED", nil), want: submitted},
		{name: "200 cancelled", reply: replay("CANCELLED", nil), want: submitted},
		{name: "200 of a later attempt", reply: replay("PENDING", func(job map[string]any) {
			job["attempt"], job["attemptToken"], job["grantRevision"] = 2, "retry-token", 3
		}), want: func(got submissionState) bool {
			return submitted(got) && got.jobAttempt == 2 && got.grantRevision == 3
		}},
		{name: "202 other token", reply: mismatch("attemptToken", "other"), want: unknown},
		{name: "202 other input hash", reply: mismatch("expectedInputHash", strings.Repeat("a", 64)), want: unknown},
		{name: "202 other Run", reply: mismatch("coreAnalysisRunId", "1"), want: unknown},
		{name: "202 other generation", reply: mismatch("deletionGeneration", 1), want: unknown},
		{name: "202 other attempt", reply: mismatch("attempt", 2), want: unknown},
		{name: "200 other config", reply: replay("PENDING", func(job map[string]any) {
			job["analysisConfigHash"] = strings.Repeat("a", 64)
		}), want: unknown},
		{name: "200 other delivery", reply: replay("PENDING", func(job map[string]any) {
			job["resultDeliveryPolicy"] = map[string]any{
				"policyVersion": "ANALYTICS_RESULT_DELIVERY_V1", "transportMode": "SINGLE_RESOURCE", "maxPayloadBytes": 1,
			}
		}), want: unknown},
		{name: "200 without a cutoff", reply: replay("PENDING", func(job map[string]any) {
			delete(job, "retryCutoffAt")
		}), want: unknown},
		{name: "capacity", reply: noRoom("120"), want: requeued("COMPUTE_CAPACITY_EXCEEDED", 120)},
		{name: "capacity asking for a day", reply: noRoom("86400"), want: requeued("COMPUTE_CAPACITY_EXCEEDED", 300)},
		{name: "capacity without Retry-After", reply: noRoom(""), want: unknown},
		{name: "503 temporary", reply: refuse(503, "TEMPORARY_DEPENDENCY_FAILURE"), want: unknown},
		{name: "422 input hash", reply: refuse(422, "INPUT_HASH_MISMATCH"), want: failed("INPUT_HASH_MISMATCH")},
		{name: "422 config hash", reply: refuse(422, "ANALYSIS_CONFIG_HASH_MISMATCH"),
			want: failed("ANALYSIS_CONFIG_HASH_MISMATCH")},
		{name: "422 version", reply: refuse(422, "VERSION_INCOMPATIBLE"), want: failed("VERSION_INCOMPATIBLE")},
		{name: "422 schema", reply: refuse(422, "INPUT_SCHEMA_UNSUPPORTED"), want: failed("INPUT_SCHEMA_UNSUPPORTED")},
		{name: "422 identity", reply: refuse(422, "ARTIFACT_IDENTITY_CONFLICT"),
			want: failed("ARTIFACT_IDENTITY_CONFLICT")},
		{name: "422 request", reply: refuse(422, "REQUEST_INVALID"), want: failed("INTERNAL_ERROR"),
			err: contract.ErrDefect},
		{name: "409 key", reply: refuse(409, "IDEMPOTENCY_CONFLICT"), want: failed("INTERNAL_ERROR"),
			err: contract.ErrDefect},
		{name: "409 artifact", reply: refuse(409, "ARTIFACT_IDENTITY_CONFLICT"), want: failed("INTERNAL_ERROR"),
			err: contract.ErrDefect},
		{name: "409 expired grant", reply: refuse(409, "INPUT_REFERENCE_EXPIRED"),
			want: requeued("INPUT_GRANT_EXPIRED", 5)},
		{name: "409 deleted", reply: refuse(409, "RUN_DELETED"), want: func(got submissionState) bool {
			return got.phase == "OBSOLETE" && got.run == "PENDING" && got.failure == "" && !got.leased
		}},
		{name: "400 key", reply: refuse(400, "IDEMPOTENCY_KEY_INVALID"), want: failed("INTERNAL_ERROR"),
			err: contract.ErrDefect},
		{name: "401", reply: refuse(401, "UNAUTHORIZED"), want: requeued("COMPUTE_ACCESS_REFUSED", 5),
			err: contract.ErrAccessRefused},
		{name: "403", reply: raw(403, "text/plain", "forbidden"), want: requeued("COMPUTE_ACCESS_REFUSED", 5),
			err: contract.ErrAccessRefused},
		{name: "no route", reply: raw(404, "application/json", `{"detail":"Not Found"}`),
			want: requeued("COMPUTE_ACCESS_REFUSED", 5), err: contract.ErrAccessRefused},
		{name: "timeout", reply: func(http.ResponseWriter, analyticsCall) bool {
			time.Sleep(s.settings.RequestTimeout + 500*time.Millisecond)
			return true
		}, want: unknown},
		{name: "disconnect", reply: disconnect, want: unknown},
		{name: "unreadable 202", reply: raw(202, "application/json", `{`), want: unknown},
		{name: "202 not JSON", reply: raw(202, "text/html", `<html>`), want: unknown},
		{name: "422 without a code", reply: raw(422, "application/json", `{"detail":[]}`), want: unknown},
		{name: "redirect", reply: raw(307, "application/json", `{}`), want: unknown},
		{name: "429", reply: refuse(429, "RATE_LIMITED"), want: unknown},
		{name: "500", reply: refuse(500, "INTERNAL_ERROR"), want: unknown},
	}
}

// AIW-A16 and the rejections of AIW-A22: each answer to a first send stores what the table of D9-3 says. The
// table is split so that each part stays within the time of one rig.
func TestAnalysisSubmissionConfirmsAJob(t *testing.T) {
	s := newSubmissionRig(t)
	followResponses(t, s, responseRows(s)[:firstRefusal])
}

func TestAnalysisSubmissionFollowsARefusal(t *testing.T) {
	s := newSubmissionRig(t)
	followResponses(t, s, responseRows(s)[firstRefusal:firstLostAnswer])
}

func TestAnalysisSubmissionKeepsALostAnswerUnknown(t *testing.T) {
	s := newSubmissionRig(t)
	s.settings.RequestTimeout = time.Second
	s.stages = s.instance(t, s.pool, s.runner)
	followResponses(t, s, responseRows(s)[firstLostAnswer:])
}

// firstRefusal and firstLostAnswer are where responseRows turns to capacity and refusals, and to no answer.
const (
	firstRefusal    = 12
	firstLostAnswer = 30
)

func followResponses(t *testing.T, s submissionRig, rows []responseRow) {
	t.Helper()
	for index, row := range rows {
		runID := s.ready(t, index)
		s.compute.answerWith(row.reply)
		handled, err := s.stages.Submit(s.ctx)
		got := s.state(t, runID)
		if !handled || !errors.Is(err, row.err) || (row.err == nil) != (err == nil) || !row.want(got) ||
			got.leased || got.epoch != 2 {
			t.Errorf("%s: %v %v %+v", row.name, handled, err, got)
		}
		s.park(t, runID)
	}
}

// Once a send has an unknown outcome, no later refusal proves that there is no job.
func TestAnalysisSubmissionKeepsAnUnknownCreateUnknown(t *testing.T) {
	s := newSubmissionRig(t)
	stillUnknown := func(resends int, waiting string) func(submissionState) bool {
		return func(got submissionState) bool {
			return got.phase == "CREATE_UNKNOWN" && got.run == "PENDING" && got.fenced && got.failure == "" &&
				got.resends == resends && got.waiting == waiting && !got.leased
		}
	}
	for index, row := range []responseRow{
		{name: "422", reply: refuse(422, "INPUT_HASH_MISMATCH"), want: stillUnknown(1, "INPUT_HASH_MISMATCH")},
		{name: "409", reply: refuse(409, "IDEMPOTENCY_CONFLICT"), want: stillUnknown(1, "INTERNAL_ERROR")},
		{name: "400", reply: refuse(400, "IDEMPOTENCY_KEY_INVALID"), want: stillUnknown(1, "INTERNAL_ERROR")},
		{name: "expired grant", reply: refuse(409, "INPUT_REFERENCE_EXPIRED"),
			want: stillUnknown(1, "INPUT_GRANT_EXPIRED")},
		{name: "capacity", reply: noRoom("200"), want: func(got submissionState) bool {
			return stillUnknown(1, "COMPUTE_CAPACITY_EXCEEDED")(got) && got.delay >= 200 && got.delay <= 201
		}},
		// Nothing was asked about the earlier send, so these do not use the unknown budget.
		{name: "401", reply: refuse(401, "UNAUTHORIZED"), want: stillUnknown(0, "COMPUTE_ACCESS_REFUSED"),
			err: contract.ErrAccessRefused},
		{name: "deleted", reply: refuse(409, "RUN_DELETED"), want: func(got submissionState) bool {
			return got.phase == "OBSOLETE" && got.run == "PENDING" && got.fenced
		}},
	} {
		runID := s.ready(t, index)
		s.compute.answerWith(disconnect)
		s.submit(t, nil)
		s.due(t, runID)
		s.compute.answerWith(row.reply)
		handled, err := s.stages.Submit(s.ctx)
		got := s.state(t, runID)
		if !handled || !errors.Is(err, row.err) || (row.err == nil) != (err == nil) || !row.want(got) {
			t.Errorf("%s: %v %v %+v", row.name, handled, err, got)
		}
		s.park(t, runID)
	}
}

// AIW-A17: a resend is the same create with new grants. Earlier grants stay usable and there is one job.
func TestAnalysisSubmissionResendsTheSameCreate(t *testing.T) {
	s := newSubmissionRig(t)
	runID := s.ready(t, 0)
	s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
		s.compute.store(call)
		return disconnect(w, call)
	})
	s.submit(t, nil)
	first := s.state(t, runID)
	if first.phase != "CREATE_UNKNOWN" {
		t.Fatalf("lost answer = %+v", first)
	}
	// Not yet due, so nothing resends early.
	mustTick(t, s.ctx, s.stages.Submit, false)
	s.compute.answerWith(nil)
	s.due(t, runID)
	s.submit(t, nil)

	got := s.state(t, runID)
	calls := s.compute.sent()
	if got.phase != "SUBMITTED" || got.run != "RUNNING" || got.token != first.token || got.key != first.key ||
		got.resends != 1 || len(calls) != 2 || calls[0].key != calls[1].key || stable(t, calls[0]) != stable(t, calls[1]) ||
		s.compute.jobCount() != 1 {
		t.Fatalf("resent = %+v, calls %d", got, len(calls))
	}
	for _, role := range []string{ledgerFile, manifestFile} {
		one, two := calls[0].body[role].(map[string]any), calls[1].body[role].(map[string]any)
		if one["accessUri"] == two["accessUri"] {
			t.Fatal(role, "grant was not issued anew")
		}
		// The job may have been made by the first send, so its grants have to keep working.
		if code := s.redeem(t, calls[0], role); code != http.StatusOK {
			t.Fatal(role, "first grant", code)
		}
		if code := s.redeem(t, calls[1], role); code != http.StatusOK {
			t.Fatal(role, "second grant", code)
		}
	}
}

// AIW-A18 and AIW-A20: eight resends without an answer hold the Run, across instances that start anew.
func TestAnalysisSubmissionHoldsAnUnknownCreate(t *testing.T) {
	s := newSubmissionRig(t)
	runID := s.ready(t, 0)
	deadline := func() (at time.Time) {
		if err := s.pool.QueryRow(s.ctx, `SELECT preparation_deadline_at FROM trading_analysis_runs WHERE id=$1`,
			runID).Scan(&at); err != nil {
			t.Fatal(err)
		}

		return at
	}
	admitted := deadline()
	s.compute.answerWith(refuse(500, "INTERNAL_ERROR"))

	delays := []float64{5, 10, 20, 40, 80, 120, 120, 120}
	for send := range 9 {
		stages := s.instance(t, s.pool, s.runner)
		handled, err := stages.Submit(s.ctx)
		got := s.state(t, runID)
		last := send == 8
		if !handled || errors.Is(err, contract.ErrCreateHeld) != last || (err != nil) != last || got.resends != send ||
			got.run != "PENDING" || got.failure != "" || !got.fenced {
			t.Fatalf("send %d = %v %+v", send, err, got)
		}
		if last {
			if got.phase != "CREATE_HELD" {
				t.Fatalf("held = %+v", got)
			}
		} else if got.phase != "CREATE_UNKNOWN" || got.delay < delays[send] || got.delay > delays[send]+0.25 {
			t.Fatalf("send %d waits %+v", send, got)
		}
		s.due(t, runID)
	}

	if !deadline().Equal(admitted) {
		t.Fatal("new instances and claims moved the deadline", admitted, deadline())
	}

	// The count a Worker alerts from does not depend on the tick that held the Run.
	held := func(want int) {
		t.Helper()
		if got, err := s.instance(t, s.pool, s.runner).CountHeld(s.ctx); err != nil || got != want {
			t.Fatal("held", got, err)
		}
	}
	held(1)

	// Nothing claims a held Run, also past its deadline.
	s.passDeadline(t, runID)
	mustTick(t, s.ctx, s.stages.Submit, false)
	mustTick(t, s.ctx, s.stages.Prepare, false)
	if got := s.state(t, runID); got.phase != "CREATE_HELD" || got.run != "PENDING" || len(s.compute.sent()) != 9 {
		t.Fatalf("held = %+v after %d sends", got, len(s.compute.sent()))
	}

	// A crash between the eighth intent and its answer leaves a claim that finds the budget used up.
	second := s.ready(t, 1)
	s.compute.answerWith(disconnect)
	s.submit(t, nil)
	s.exec(t, `UPDATE trading_analysis_dispatches SET unknown_resends=8 WHERE run_id=$1`, second)
	s.due(t, second)
	sent := len(s.compute.sent())
	s.submit(t, contract.ErrCreateHeld)
	held(2)
	if got := s.state(t, second); got.phase != "CREATE_HELD" || got.resends != 8 || len(s.compute.sent()) != sent {
		t.Fatalf("held at claim = %+v", got)
	}
}

// AIW-A19 and AIW-A20: the deadline fails a Run that cannot have a job, and only such a Run.
func TestAnalysisSubmissionKeepsThePreparationDeadline(t *testing.T) {
	s := newSubmissionRig(t)
	expired := func(t *testing.T, runID int64) {
		t.Helper()
		got := s.state(t, runID)
		if got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.failure != "TEMPORARY_DEPENDENCY_FAILURE" ||
			!got.retryable || got.fenced || got.leased {
			t.Fatalf("expired = %+v", got)
		}
	}

	queued := s.run(t, 0)
	s.passDeadline(t, queued)
	mustTick(t, s.ctx, s.stages.Prepare, true)
	expired(t, queued)
	s.mustHaveRows(t, 0, 0)

	bound := s.ready(t, 1)
	s.passDeadline(t, bound)
	s.submit(t, nil)
	expired(t, bound)

	// A definite no-job answer after the deadline closes the Run in the same write.
	refused := s.ready(t, 2)
	s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
		s.passDeadline(t, refused)
		return noRoom("5")(w, call)
	})
	s.submit(t, nil)
	expired(t, refused)

	// With the fence and no answer the Run stays, and the resend past the deadline still confirms it (C6).
	unknown := s.ready(t, 3)
	s.compute.answerWith(disconnect)
	s.submit(t, nil)
	s.passDeadline(t, unknown)
	s.due(t, unknown)
	s.submit(t, nil)
	if got := s.state(t, unknown); got.phase != "CREATE_UNKNOWN" || got.run != "PENDING" || got.resends != 1 {
		t.Fatalf("past the deadline = %+v", got)
	}
	s.compute.answerWith(nil)
	s.due(t, unknown)
	s.submit(t, nil)
	if got := s.state(t, unknown); got.phase != "SUBMITTED" || got.run != "RUNNING" {
		t.Fatalf("late job = %+v", got)
	}

	// The deadline is compared with the database clock after the parents are locked.
	waiting := s.ready(t, 4)
	sent := len(s.compute.sent())
	s.exec(t, `UPDATE trading_analysis_runs SET preparation_deadline_at=clock_timestamp()+interval '700 milliseconds'
WHERE id=$1`, waiting)
	barrier, holder := s.heldBy(t, `SELECT 1 FROM trading_books WHERE id=$1 FOR UPDATE`, s.book)
	done := make(chan error, 1)
	go func() {
		_, err := s.stages.Submit(s.ctx)
		done <- err
	}()
	s.mustQueue(t, holder, 1)
	time.Sleep(time.Second)
	if err := barrier.Commit(s.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || len(s.compute.sent()) != sent {
		t.Fatal(err, len(s.compute.sent())-sent)
	}
	expired(t, waiting)
}

// AIW-A19: preparation failures that pass are retried until the deadline, with their own counter.
func TestAnalysisSubmissionRetriesPreparationUntilTheDeadline(t *testing.T) {
	s := newSubmissionRig(t)
	runID := s.run(t, 0)
	// The input root cannot be written while a file stands where the Revision directory would be.
	blocked := filepath.Join(s.root, s.revision)
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	for attempt, delay := range []float64{5, 10, 20} {
		mustTick(t, s.ctx, s.stages.Prepare, true)
		got := s.state(t, runID)
		if got.phase != "PENDING" || got.run != "PENDING" || got.prepareFailures != attempt+1 || got.createFailures != 0 ||
			got.delay < delay || got.delay > delay+0.25 || got.leased {
			t.Fatalf("attempt %d = %+v", attempt, got)
		}
		s.due(t, runID)
	}
	s.passDeadline(t, runID)
	mustTick(t, s.ctx, s.stages.Prepare, true)
	if got := s.state(t, runID); got.run != "FAILED" || got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || !got.retryable ||
		got.prepareFailures != 3 || got.phase != "TERMINAL_FAILURE" {
		t.Fatalf("expired = %+v", got)
	}

	// The next wait is never past the deadline.
	soon := s.run(t, 1)
	s.exec(t, `UPDATE trading_analysis_runs SET preparation_deadline_at=clock_timestamp()+interval '2 seconds'
WHERE id=$1`, soon)
	mustTick(t, s.ctx, s.stages.Prepare, true)
	if got := s.state(t, soon); got.phase != "PENDING" || got.delay > 2 {
		t.Fatalf("waits past the deadline %+v", got)
	}
}

// AIW-A22: a failure that trying again cannot mend closes the Run in one write.
func TestAnalysisSubmissionFailsWhatCannotBeMended(t *testing.T) {
	s := newSubmissionRig(t)

	// The builder cannot make the input of this Revision (F1): the first claim closes the Run.
	for index, tc := range []struct {
		err    error
		code   string
		reason error
	}{
		{analyticsinput.ErrUnsupported, "INPUT_SCHEMA_UNSUPPORTED", nil},
		{analyticsinput.ErrEvidenceReference, "EVIDENCE_REFERENCE_INVALID", nil},
		{analyticsinput.ErrIntegrity, "INTERNAL_ERROR", contract.ErrDefect},
	} {
		options := s.options(t)
		options.Build = func(context.Context, analyticsinput.Command, io.Writer, io.Writer) (analyticsinput.Result, error) {
			return analyticsinput.Result{}, tc.err
		}
		failing := s
		failing.preparation = assemble(t, options)
		stages := failing.instance(t, s.pool, s.runner)
		runID := s.run(t, 10+index)
		handled, err := stages.Prepare(s.ctx)
		if !handled || !errors.Is(err, tc.reason) {
			t.Fatal(tc.err, handled, err)
		}
		if got := s.state(t, runID); got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.stage != "TERMINAL" ||
			got.failure != tc.code || got.retryable || !got.completed || got.prepareFailures != 0 {
			t.Fatalf("%v = %+v", tc.err, got)
		}
		mustTick(t, s.ctx, stages.Prepare, false)
	}

	// A file over the limit of the preparation (ADR-105 C3).
	small := s.composed(t, 16)
	limited := s
	limited.preparation = small
	stages := limited.instance(t, s.pool, s.runner)
	runID := s.run(t, 0)
	mustTick(t, s.ctx, stages.Prepare, true)
	if got := s.state(t, runID); got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" ||
		got.failure != "ANALYTICS_INPUT_TOO_LARGE" || got.retryable || got.prepareFailures != 0 {
		t.Fatalf("too large = %+v", got)
	}
	mustTick(t, s.ctx, stages.Prepare, false)

	// A lost file is rebuilt with the same bytes and the create goes out.
	lost := s.ready(t, 1)
	var files []string
	for path := range s.onDisk(t) {
		files = append(files, filepath.Join(s.root, filepath.FromSlash(path)))
	}
	if len(files) != 2 {
		t.Fatal(files)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	s.submit(t, nil)
	if got := s.state(t, lost); got.phase != "SUBMITTED" || len(s.onDisk(t)) != 2 {
		t.Fatalf("restored = %+v", got)
	}

	// Another byte count comes out than the stored row says: the file cannot be made again.
	broken := s.ready(t, 2)
	sent := len(s.compute.sent())
	s.exec(t, `UPDATE trading_analysis_input_files SET byte_size=byte_size+1`)
	s.submit(t, nil)
	if got := s.state(t, broken); got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" ||
		got.failure != "INPUT_CONTENT_LENGTH_MISMATCH" || got.retryable || got.fenced || len(s.compute.sent()) != sent {
		t.Fatalf("mismatch = %+v", got)
	}
}

// AIW-A21: a source that closes while the create is out keeps the job and does not make the Run RUNNING.
func TestAnalysisSubmissionKeepsTheJobOfAClosedSource(t *testing.T) {
	for name, scope := range scopeDeletions() {
		t.Run(name, func(t *testing.T) {
			r := newPreparationDeletionRig(t)
			erase := scope.admit(t, r.analysisRig)
			s := submissionOn(t, r)
			runID := s.ready(t, 0)
			s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
				if _, err := erase(); err != nil {
					t.Error(err)
				}
				return false
			})
			s.submit(t, nil)
			got := s.state(t, runID)
			if got.phase != "OBSOLETE" || got.run != "PENDING" || got.job != "job-"+got.key || !got.fenced || got.leased ||
				got.failure != "" {
				t.Fatalf("closed during the send = %+v", got)
			}
		})
	}
}

// D9-7: a stage that starts under a closed source does nothing outside, and an answer under one fails nothing.
func TestAnalysisSubmissionStopsAtAClosedSource(t *testing.T) {
	s := newSubmissionRig(t)
	bound := s.ready(t, 0)
	s.park(t, bound)
	unknown := s.ready(t, 1)
	s.compute.answerWith(disconnect)
	s.submit(t, nil)
	answered := s.ready(t, 2)
	queued := s.run(t, 3)

	s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
		s.exec(t, `UPDATE trading_books SET status='ARCHIVED' WHERE id=$1`, s.book)
		return refuse(422, "INPUT_HASH_MISMATCH")(w, call)
	})
	s.submit(t, nil)
	if got := s.state(t, answered); got.phase != "OBSOLETE" || got.run != "PENDING" || got.fenced || got.failure != "" {
		t.Fatalf("refused under a closed Book = %+v", got)
	}

	sent := len(s.compute.sent())
	s.due(t, unknown)
	s.submit(t, nil)
	if got := s.state(t, unknown); got.phase != "OBSOLETE" || got.run != "PENDING" || !got.fenced {
		t.Fatalf("unknown under a closed Book = %+v", got)
	}
	s.due(t, bound)
	s.submit(t, nil)
	if got := s.state(t, bound); got.phase != "OBSOLETE" || got.run != "PENDING" || got.fenced {
		t.Fatalf("ready under a closed Book = %+v", got)
	}
	mustTick(t, s.ctx, s.stages.Prepare, true)
	if got := s.state(t, queued); got.phase != "OBSOLETE" || got.run != "PENDING" || got.failure != "" {
		t.Fatalf("queued under a closed Book = %+v", got)
	}
	mustTick(t, s.ctx, s.stages.Submit, false)
	if len(s.compute.sent()) != sent {
		t.Fatal("sent under a closed Book", len(s.compute.sent())-sent)
	}
}

// A lost COMMIT leaves a state that a later claim reads: before the send nothing went out, and after it the
// create is resent under the same identity.
func TestAnalysisSubmissionSurvivesALostCommit(t *testing.T) {
	for name, tc := range map[string]struct {
		commit int
		mode   int32
	}{
		"prepared not sent": {0, testpostgres.CommitNotSent},
		"prepared hidden":   {0, testpostgres.CommitResponseHidden},
		"intent not sent":   {1, testpostgres.CommitNotSent},
		"intent hidden":     {1, testpostgres.CommitResponseHidden},
		"result not sent":   {2, testpostgres.CommitNotSent},
		"result hidden":     {2, testpostgres.CommitResponseHidden},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSubmissionRig(t)
			runID := s.run(t, 0)
			if tc.commit > 0 {
				mustTick(t, s.ctx, s.stages.Prepare, true)
			}
			stages, fault := s.losingCommit(t, max(tc.commit, 1), tc.mode)
			tick := stages.Submit
			if tc.commit == 0 {
				tick = stages.Prepare
			}
			handled, err := tick(s.ctx)
			if !handled || !errors.Is(err, contract.ErrUnavailable) || !fault() {
				t.Fatal(handled, err, fault())
			}

			committed := tc.mode == testpostgres.CommitResponseHidden
			got := s.state(t, runID)
			want := map[int][2]string{0: {"PENDING", "SUBMIT_READY"}, 1: {"SUBMIT_READY", "CREATE_UNKNOWN"},
				2: {"CREATE_UNKNOWN", "SUBMITTED"}}[tc.commit]
			if phase := want[map[bool]int{false: 0, true: 1}[committed]]; got.phase != phase {
				t.Fatalf("after the lost commit = %+v, want %s", got, phase)
			}
			if sent := len(s.compute.sent()); sent != map[int]int{0: 0, 1: 0, 2: 1}[tc.commit] {
				t.Fatal("sent", sent)
			}

			// The lease is still held where the commit did not happen; running it out stands for the time passing.
			if _, err := s.pool.Exec(s.ctx, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp()
WHERE run_id=$1 AND lease_nonce IS NOT NULL`, runID); err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if _, err := s.stages.Prepare(s.ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := s.stages.Submit(s.ctx); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.state(t, runID); got.phase != "SUBMITTED" || got.run != "RUNNING" || s.compute.jobCount() != 1 {
				t.Fatalf("recovered = %+v", got)
			}
		})
	}
}

type queryStarted func(string)

func (f queryStarted) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	f(data.SQL)
	return ctx
}

func (queryStarted) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// losingCommit composes an instance whose numbered COMMIT is lost. A Submit commits its intent and then its
// result; a Prepare commits once. The preparation and the grants keep their own pool.
func (s submissionRig) losingCommit(t *testing.T, number int, mode int32) (*submission.Submission, func() bool) {
	t.Helper()
	var wire *testpostgres.CommitWire
	var fault *testpostgres.CommitFaultConn
	commits := 0
	config := s.pool.Config()
	config.ConnConfig.Tracer = queryStarted(func(sql string) {
		if sql == "commit" {
			if commits++; commits == number {
				fault = wire.Arm(mode, nil)
			}
		}
	})
	wire = testpostgres.OpenCommitWire(t, s.ctx, config)
	runner, err := database.NewRunner(wire.Pool, database.Options{
		CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {},
	})
	if err != nil {
		t.Fatal(err)
	}

	return s.instance(t, wire.Pool, runner), func() bool { return fault != nil && fault.Triggered() }
}

func TestAnalysisSubmissionSettingsAreChecked(t *testing.T) {
	s := newSubmissionRig(t)
	for name, change := range map[string]func(*submission.Options){
		"short submit lease":  func(o *submission.Options) { o.SubmitLease = 59 * time.Second },
		"short prepare lease": func(o *submission.Options) { o.PrepareLease = 59 * time.Second },
		"plain HTTP":          func(o *submission.Options) { o.ComputeOrigin = "http://compute.internal" },
		"origin with a path":  func(o *submission.Options) { o.ComputeOrigin = "https://compute.internal/v1" },
		"no credential":       func(o *submission.Options) { o.Credential = nil },
		"no grants":           func(o *submission.Options) { o.Issue = nil },
		"no preparation":      func(o *submission.Options) { o.Prepare = nil },
		"no restore":          func(o *submission.Options) { o.Restore = nil },
		"negative payload":    func(o *submission.Options) { o.MaxPayloadBytes = -1 },
	} {
		options := submission.Options{
			Pool: s.pool, Runner: s.runner,
			BindSource:    func(scope *database.Scope) record.LockSource { return recordadmission.Bind(s.pool, scope) },
			Prepare:       s.preparation.Prepare,
			Restore:       s.preparation.Restore,
			Issue:         s.grants.Issue,
			ComputeOrigin: s.server.URL, Credential: s.settings.Credential,
		}
		change(&options)
		if built, err := submission.New(options); !errors.Is(err, contract.ErrInvalidArgument) || built != nil {
			t.Error(name, err)
		}
	}
}
