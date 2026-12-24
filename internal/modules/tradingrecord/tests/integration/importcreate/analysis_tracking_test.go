package importcreate_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	trackcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// D13 unit U6: polling a confirmed Analytics job and the end of it. The acceptance criteria are APG-A01 to
// APG-A06 of the design.

const statusPath = "/trading-review/analytics-jobs/"

// serveStatus answers the status of a stored job, and 404 JOB_NOT_FOUND for any other ID.
func (f *fakeAnalytics) serveStatus(w http.ResponseWriter, r *http.Request) {
	jobID, ok := strings.CutPrefix(r.URL.Path, statusPath)
	if !ok || r.Header.Get("X-Internal-Api-Key") != computeCredential {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	f.mu.Lock()
	f.asked = append(f.asked, jobID)
	observe := f.observe
	var job map[string]any
	for _, stored := range f.jobs {
		if stored["jobId"] == jobID {
			job = maps(stored)
		}
	}
	f.mu.Unlock()

	if observe != nil && observe(w, r, job) {
		return
	}
	if job == nil {
		answer(w, http.StatusNotFound, map[string]any{"code": "JOB_NOT_FOUND"})
		return
	}
	answer(w, http.StatusOK, job)
}

func (f *fakeAnalytics) observeWith(observe func(http.ResponseWriter, *http.Request, map[string]any) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observe = observe
}

func (f *fakeAnalytics) polled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.asked)
}

// reports answers with the stored job as change leaves it.
func reports(change func(map[string]any)) func(http.ResponseWriter, *http.Request, map[string]any) bool {
	return func(w http.ResponseWriter, _ *http.Request, job map[string]any) bool {
		change(job)
		answer(w, http.StatusOK, job)
		return true
	}
}

func inStatus(status string) func(map[string]any) {
	return func(job map[string]any) { job["status"] = status }
}

var resultHash = strings.Repeat("ab", 32)

func completedJob(job map[string]any) {
	job["status"], job["terminalPayloadId"], job["resultHash"] = "COMPLETED", "payload-1", resultHash
}

func failedJob(code string, retryable bool) func(map[string]any) {
	return func(job map[string]any) {
		job["status"] = "FAILED"
		job["failure"] = map[string]any{"code": code, "message": code, "retryable": retryable}
	}
}

type trackingRig struct {
	submissionRig
	tracking *tracking.Tracking
}

func newTrackingRig(t *testing.T) trackingRig {
	t.Helper()

	return trackingOn(t, newSubmissionRig(t))
}

func trackingOn(t *testing.T, s submissionRig) trackingRig {
	t.Helper()
	r := trackingRig{submissionRig: s}
	r.tracking = r.tracker(t, s.pool, s.runner, 5*time.Second)

	return r
}

// tracker is one more Worker over the same database and Compute.
func (r trackingRig) tracker(t *testing.T, pool *pgxpool.Pool, runner *database.Runner, timeout time.Duration,
) *tracking.Tracking {
	t.Helper()
	built, err := bootstrap.NewAnalysisTracking(pool, runner, r.preparation, r.grants,
		bootstrap.AnalysisTrackingSettings{
			ComputeOrigin: r.server.URL, ComputeRootCAs: r.settings.ComputeRootCAs, Credential: r.settings.Credential,
			RequestTimeout: timeout,
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(built.Close)

	return built
}

// submitted admits a Run and takes it to a confirmed job.
func (r trackingRig) submitted(t *testing.T, index int) int64 {
	t.Helper()
	runID := r.ready(t, index)
	r.submit(t, nil)
	if got := r.tracked(t, runID); got.phase != "SUBMITTED" || got.run != "RUNNING" {
		t.Fatalf("submitted = %+v", got)
	}

	return runID
}

func (r trackingRig) poll(t *testing.T, want error) {
	t.Helper()
	handled, err := r.tracking.Poll(r.ctx)
	if !handled || !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Fatalf("poll = %v, %v; want %v", handled, err, want)
	}
}

func (r trackingRig) nothingDue(t *testing.T) {
	t.Helper()
	if handled, err := r.tracking.Poll(r.ctx); handled || err != nil {
		t.Fatalf("poll = %v, %v; want nothing due", handled, err)
	}
}

type trackState struct {
	phase, run, stage, failure, waiting, job, confirmed, payload, result string
	retryable, leased, completed, cancelDue, polled, cutoff              bool
	attempt, grantRevision, failures                                     int
	epoch, runVersion                                                    int64
	// delay is how long after its last write the Dispatch is due, in seconds.
	delay float64
}

func (r trackingRig) tracked(t *testing.T, runID int64) trackState {
	t.Helper()
	var out trackState
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.status,r.status,r.progress_stage,COALESCE(r.failure_code,''),COALESCE(d.last_failure_code,''),
  COALESCE(d.job_id,''),COALESCE(d.compute_attempt_token,''),COALESCE(d.terminal_payload_id,''),
  COALESCE(d.terminal_result_hash,''),
  COALESCE(r.failure_retryable,false),d.lease_nonce IS NOT NULL,r.completed_at IS NOT NULL,
  d.cancel_next_at IS NOT NULL,d.last_polled_at IS NOT NULL,d.retry_cutoff_at IS NOT NULL,
  COALESCE(d.job_attempt,0),COALESCE(d.grant_revision,0),d.poll_failures,d.claim_epoch,r.version,
  extract(epoch FROM d.next_attempt_at-d.updated_at)
FROM trading_analysis_dispatches d JOIN trading_analysis_runs r ON r.id=d.run_id WHERE d.run_id=$1`, runID).
		Scan(&out.phase, &out.run, &out.stage, &out.failure, &out.waiting, &out.job, &out.confirmed, &out.payload,
			&out.result, &out.retryable, &out.leased, &out.completed, &out.cancelDue, &out.polled, &out.cutoff,
			&out.attempt, &out.grantRevision, &out.failures, &out.epoch, &out.runVersion, &out.delay); err != nil {
		t.Fatal(err)
	}

	return out
}

func (s trackState) running() bool {
	return s.run == "RUNNING" && s.stage == "DISPATCHING" && s.failure == "" && !s.completed
}

// The create records when its grants run out, which a later grant replacement waits for (D13-4).
func TestAnalysisTrackingKnowsWhenTheSentGrantsExpire(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)

	sent := r.compute.sent()[0].body["ledgerRevisionContent"].(map[string]any)["expiresAt"].(string)
	expires, err := time.Parse(time.RFC3339Nano, sent)
	if err != nil {
		t.Fatal(err)
	}
	var stored time.Time
	if err := r.pool.QueryRow(r.ctx, `SELECT grant_expires_at FROM trading_analysis_dispatches WHERE run_id=$1`,
		runID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Equal(expires.Truncate(time.Microsecond)) {
		t.Fatal("stored", stored, "sent", expires)
	}
}

// APG-A01: two instances poll one job once, and a claim that lost its lease stores nothing.
func TestAnalysisTrackingPollsEachJobOnce(t *testing.T) {
	r := newTrackingRig(t)
	other := r.tracker(t, r.other, r.secondRunner(t), 5*time.Second)
	runID := r.submitted(t, 0)

	arrived, proceed := make(chan struct{}), make(chan struct{})
	r.compute.observeWith(func(w http.ResponseWriter, req *http.Request, job map[string]any) bool {
		close(arrived)
		<-proceed
		return reports(failedJob("RETRY_EXHAUSTED", false))(w, req, job)
	})
	stale := make(chan error, 1)
	go func() {
		_, err := r.tracking.Poll(r.ctx)
		stale <- err
	}()
	<-arrived

	if handled, err := other.Poll(r.ctx); handled || err != nil {
		t.Fatal("a leased job was polled again", handled, err)
	}
	before := r.tracked(t, runID)
	r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)

	var during trackState
	r.compute.observeWith(func(w http.ResponseWriter, req *http.Request, job map[string]any) bool {
		during = r.tracked(t, runID)
		return reports(inStatus("RUNNING"))(w, req, job)
	})
	if handled, err := other.Poll(r.ctx); !handled || err != nil {
		t.Fatal("reclaim", handled, err)
	}
	want := before
	want.epoch, want.delay = before.epoch+1, during.delay
	if during != want {
		t.Fatalf("a reclaim changed more than the claim: %+v after %+v", during, before)
	}
	reclaimed := r.tracked(t, runID)

	close(proceed)
	if err := <-stale; err != nil {
		t.Fatal(err)
	}
	if got := r.tracked(t, runID); got != reclaimed {
		t.Fatalf("the stale claim wrote %+v over %+v", got, reclaimed)
	}
	if asked := r.compute.polled(); len(asked) != 2 {
		t.Fatal("status calls", asked)
	}

	// A lease that ran out is not taken back even when nobody else claimed the job.
	r.due(t, runID)
	r.compute.observeWith(func(w http.ResponseWriter, req *http.Request, job map[string]any) bool {
		r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
		return reports(completedJob)(w, req, job)
	})
	r.poll(t, nil)
	if got := r.tracked(t, runID); got.phase != "SUBMITTED" || !got.running() || got.payload != "" {
		t.Fatalf("expired lease = %+v", got)
	}
}

// APG-A02: every value a status is compared by closes the Run when it disagrees.
func TestAnalysisTrackingFailsAMismatchedAnswer(t *testing.T) {
	r := newTrackingRig(t)
	other := strings.Repeat("a", 64)
	set := func(name string, value any) func(map[string]any) {
		return func(job map[string]any) { job[name] = value }
	}
	versionSet := func(name, value string) func(map[string]any) {
		return func(job map[string]any) {
			changed := maps(job["targetVersionSet"].(map[string]any))
			changed[name] = value
			job["targetVersionSet"] = changed
		}
	}

	for index, tc := range []struct {
		name   string
		change func(map[string]any)
		// seen answers once before the change, so that there is a stored value to disagree with.
		seen bool
	}{
		{name: "jobId", change: set("jobId", "job-other")},
		{name: "coreLogicalJobId", change: set("coreLogicalJobId", "1")},
		{name: "coreAnalysisRunId", change: set("coreAnalysisRunId", "1")},
		{name: "kind", change: set("kind", "NORMALIZATION")},
		{name: "expectedInputHash", change: set("expectedInputHash", other)},
		{name: "inputHashSpecificationVersion", change: set("inputHashSpecificationVersion", "OTHER_V2")},
		{name: "analysisConfigHash", change: set("analysisConfigHash", other)},
		{name: "targetVersionSet content", change: versionSet("implementationDigest", "other-digest")},
		{name: "targetVersionSet hash", change: versionSet("versionSetHash", other)},
		{name: "retryPolicyVersion", change: set("retryPolicyVersion", "ANALYTICS_RETRY_V2")},
		{name: "resultDeliveryPolicy", change: set("resultDeliveryPolicy", map[string]any{
			"policyVersion": "ANALYTICS_RESULT_DELIVERY_V1", "transportMode": "SINGLE_RESOURCE", "maxPayloadBytes": 1,
		})},
		{name: "deletionGeneration", change: set("deletionGeneration", 1)},
		{name: "attemptToken", change: set("attemptToken", "other-token")},
		{name: "retryCutoffAt", change: set("retryCutoffAt", "2026-12-25T01:02:03.456790+00:00"), seen: true},
		{name: "of a completed job", change: func(job map[string]any) {
			completedJob(job)
			job["expectedInputHash"] = other
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID := r.submitted(t, index)
			if tc.seen {
				r.compute.observeWith(nil)
				r.poll(t, nil)
				r.due(t, runID)
			}
			r.compute.observeWith(reports(tc.change))
			r.poll(t, trackcontract.ErrDefect)

			got := r.tracked(t, runID)
			// A job that ended needs no cancellation.
			cancel := tc.name != "of a completed job"
			if got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.stage != "TERMINAL" || !got.completed ||
				got.failure != "INTERNAL_ERROR" || got.retryable || got.leased || got.cancelDue != cancel ||
				got.payload != "" {
				t.Fatalf("mismatch = %+v", got)
			}
			r.nothingDue(t)
		})
	}
}

// APG-A02: an answer older than what is stored changes nothing, and a sent retry's token is accepted.
func TestAnalysisTrackingDropsALateAnswer(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	first := r.compute.sent()[0].body["attemptToken"].(string)

	r.compute.observeWith(reports(func(job map[string]any) { job["grantRevision"] = 1 }))
	r.poll(t, nil)
	seen := r.tracked(t, runID)
	if seen.grantRevision != 1 || seen.attempt != 1 || seen.confirmed != first || !seen.cutoff || !seen.running() {
		t.Fatalf("observed = %+v", seen)
	}

	// Only the claim and the schedule move.
	unchanged := func(before trackState) {
		t.Helper()
		got := r.tracked(t, runID)
		want := before
		want.epoch, want.delay = got.epoch, got.delay
		if got != want || got.delay != 5 {
			t.Fatalf("a late answer wrote %+v over %+v", got, before)
		}
	}
	r.due(t, runID)
	r.compute.observeWith(reports(failedJob("RETRY_EXHAUSTED", false)))
	r.poll(t, nil)
	unchanged(seen)

	// A retry was sent under a new token and is not confirmed: either token is this job's.
	r.exec(t, `UPDATE trading_analysis_dispatches SET attempt_token='next-token',update_expected_revision=1
WHERE run_id=$1`, runID)
	r.due(t, runID)
	r.compute.observeWith(reports(func(job map[string]any) { job["status"], job["grantRevision"] = "RUNNING", 1 }))
	r.poll(t, nil)
	r.due(t, runID)
	r.compute.observeWith(reports(func(job map[string]any) {
		job["attempt"], job["attemptToken"], job["grantRevision"] = 2, "next-token", 2
	}))
	r.poll(t, nil)
	applied := r.tracked(t, runID)
	var expecting bool
	if err := r.pool.QueryRow(r.ctx, `SELECT update_expected_revision IS NOT NULL FROM trading_analysis_dispatches
WHERE run_id=$1`, runID).Scan(&expecting); err != nil {
		t.Fatal(err)
	}
	if applied.attempt != 2 || applied.grantRevision != 2 || applied.confirmed != "next-token" || expecting ||
		!applied.running() {
		t.Fatalf("applied retry = %+v, expecting %v", applied, expecting)
	}

	// The earlier attempt answering now is late, not a mismatch.
	r.due(t, runID)
	r.compute.observeWith(reports(func(job map[string]any) { job["grantRevision"] = 2 }))
	r.poll(t, nil)
	unchanged(applied)
}

// APG-A03: a completed job is handed to publication, once.
func TestAnalysisTrackingHandsOverACompletedJob(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)

	for _, status := range []string{"PENDING", "RUNNING"} {
		r.compute.observeWith(reports(inStatus(status)))
		r.poll(t, nil)
		got := r.tracked(t, runID)
		if got.phase != "SUBMITTED" || !got.running() || got.delay != 5 || got.leased || !got.polled ||
			got.failures != 0 {
			t.Fatalf("%s = %+v", status, got)
		}
		r.nothingDue(t)
		r.due(t, runID)
	}

	r.compute.observeWith(reports(completedJob))
	r.poll(t, nil)
	got := r.tracked(t, runID)
	if got.phase != "RESULT_READY" || got.run != "RUNNING" || got.stage != "PERSISTING_RESULT" || got.completed ||
		got.failure != "" || got.payload != "payload-1" || got.result != resultHash || got.leased {
		t.Fatalf("completed = %+v", got)
	}
	r.due(t, runID)
	r.nothingDue(t)

	// The same observation again, as after a replay, leaves the Run as it is.
	r.exec(t, `UPDATE trading_analysis_dispatches SET status='SUBMITTED' WHERE run_id=$1`, runID)
	r.poll(t, nil)
	again := r.tracked(t, runID)
	again.epoch, again.delay = got.epoch, got.delay
	if again != got {
		t.Fatalf("repeated = %+v after %+v", again, got)
	}
}

// APG-A04: a job that did not complete closes its Run with the code of D13-7.
func TestAnalysisTrackingClosesAnEndedJob(t *testing.T) {
	r := newTrackingRig(t)
	type ending struct {
		change    func(map[string]any)
		code      string
		retryable bool
		err       error
	}
	cases := map[string]ending{
		"outside the enum": {failedJob("SOMETHING_ELSE", true), "INTERNAL_ERROR", false, trackcontract.ErrDefect},
		"cancelled":        {inStatus("CANCELLED"), "INTERNAL_ERROR", false, trackcontract.ErrDefect},
		"retryable":        {failedJob("TEMPORARY_DEPENDENCY_FAILURE", true), "TEMPORARY_DEPENDENCY_FAILURE", true, nil},
		"internal":         {failedJob("INTERNAL_ERROR", false), "INTERNAL_ERROR", false, nil},
	}
	for _, code := range []string{"RETRY_EXHAUSTED", "INPUT_CONTENT_LENGTH_MISMATCH", "INPUT_CONTENT_HASH_MISMATCH",
		"INPUT_SCHEMA_UNSUPPORTED", "INPUT_HASH_MISMATCH", "ANALYSIS_CONFIG_HASH_MISMATCH",
		"ENGINE_INVARIANT_VIOLATION", "RESULT_INTEGRITY_FAILURE", "RESULT_PAYLOAD_TOO_LARGE"} {
		cases[code] = ending{failedJob(code, false), code, false, nil}
	}

	index := 0
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			index++
			r.compute.observeWith(nil)
			runID := r.submitted(t, index)
			r.compute.observeWith(reports(tc.change))
			r.poll(t, tc.err)

			got := r.tracked(t, runID)
			if got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.stage != "TERMINAL" || !got.completed ||
				got.failure != tc.code || got.retryable != tc.retryable || got.cancelDue || got.leased {
				t.Fatalf("ended = %+v", got)
			}
			r.nothingDue(t)
		})
	}
}

// APG-A04: the Run and the Dispatch change in one transaction, and a lost COMMIT is read by the next claim.
func TestAnalysisTrackingSurvivesALostCommit(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(map[string]any)
		phase  string
		mode   int32
	}{
		"failed not sent":    {failedJob("RETRY_EXHAUSTED", false), "TERMINAL_FAILURE", testpostgres.CommitNotSent},
		"failed hidden":      {failedJob("RETRY_EXHAUSTED", false), "TERMINAL_FAILURE", testpostgres.CommitResponseHidden},
		"completed not sent": {completedJob, "RESULT_READY", testpostgres.CommitNotSent},
		"completed hidden":   {completedJob, "RESULT_READY", testpostgres.CommitResponseHidden},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTrackingRig(t)
			runID := r.submitted(t, 0)
			r.compute.observeWith(reports(tc.change))
			// A poll commits its check, which writes nothing, and then its result.
			stages, fault := r.losingPoll(t, 2, tc.mode)
			handled, err := stages.Poll(r.ctx)
			if !handled || !errors.Is(err, trackcontract.ErrUnavailable) || !fault() {
				t.Fatal(handled, err, fault())
			}

			got := r.tracked(t, runID)
			if tc.mode == testpostgres.CommitNotSent {
				if got.phase != "SUBMITTED" || !got.running() || got.payload != "" {
					t.Fatalf("after the lost commit = %+v", got)
				}
				r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
				r.poll(t, nil)
				got = r.tracked(t, runID)
			}
			if got.phase != tc.phase || (got.run == "FAILED") != (tc.phase == "TERMINAL_FAILURE") ||
				(got.payload != "") != (tc.phase == "RESULT_READY") {
				t.Fatalf("recovered = %+v", got)
			}
			r.nothingDue(t)
		})
	}
}

// losingPoll composes an instance whose numbered COMMIT is lost.
func (r trackingRig) losingPoll(t *testing.T, number int, mode int32) (*tracking.Tracking, func() bool) {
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

	return r.tracker(t, wire.Pool, runner, 5*time.Second), func() bool { return fault != nil && fault.Triggered() }
}

// APG-A05: a job Compute does not have is held without sending anything else.
func TestAnalysisTrackingHoldsAJobItCannotJudge(t *testing.T) {
	r := newTrackingRig(t)
	for index, tc := range []struct {
		name    string
		status  int
		code    string
		waiting string
	}{
		{"not found", http.StatusNotFound, "JOB_NOT_FOUND", "JOB_NOT_FOUND"},
		{"state conflict", http.StatusConflict, "JOB_STATE_CONFLICT", "JOB_STATE_CONFLICT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.compute.observeWith(nil)
			runID := r.submitted(t, index)
			sent := len(r.compute.sent())
			r.compute.observeWith(func(w http.ResponseWriter, _ *http.Request, _ map[string]any) bool {
				answer(w, tc.status, map[string]any{"code": tc.code})
				return true
			})
			r.poll(t, trackcontract.ErrPollHeld)

			got := r.tracked(t, runID)
			if got.phase != "POLL_HELD" || !got.running() || got.waiting != tc.waiting || got.leased || got.cancelDue {
				t.Fatalf("held = %+v", got)
			}
			r.due(t, runID)
			r.nothingDue(t)
			mustTick(t, r.ctx, r.stages.Submit, false)
			if len(r.compute.sent()) != sent {
				t.Fatal("a create was sent for a held job")
			}
			if held, err := r.tracking.CountHeld(r.ctx); err != nil || held != index+1 {
				t.Fatal("held count", held, err)
			}
		})
	}
}

// APG-A05: without a usable answer the Run is left alone, and the backoff continues in another instance.
func TestAnalysisTrackingBacksOffWithoutAnAnswer(t *testing.T) {
	r := newTrackingRig(t)
	restarted := r.tracker(t, r.other, r.secondRunner(t), 5*time.Second)
	impatient := r.tracker(t, r.pool, r.runner, 200*time.Millisecond)
	runID := r.submitted(t, 0)

	respond := func(status int, body map[string]any) func(http.ResponseWriter, *http.Request, map[string]any) bool {
		return func(w http.ResponseWriter, _ *http.Request, _ map[string]any) bool {
			answer(w, status, body)
			return true
		}
	}
	const unreadable, refused = "STATUS_UNAVAILABLE", "COMPUTE_ACCESS_REFUSED"
	failures := 0
	// expect polls once and checks that only the count and the schedule of the Dispatch moved.
	expect := func(name string, poll trackcontract.Tick, want error, waiting string,
		observe func(http.ResponseWriter, *http.Request, map[string]any) bool,
	) {
		t.Helper()
		r.compute.observeWith(observe)
		before := r.tracked(t, runID)
		handled, err := poll(r.ctx)
		if !handled || !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Fatal(name, handled, err)
		}
		failures++
		got := r.tracked(t, runID)
		delay := min(5*float64(int(1)<<min(failures-1, 10)), 300)
		if got.phase != "SUBMITTED" || !got.running() || got.runVersion != before.runVersion || got.leased ||
			got.failures != failures || got.waiting != waiting || got.delay < delay || got.delay > delay+0.25 ||
			got.polled || got.confirmed != "" {
			t.Fatalf("%s = %+v, want delay %v after %d failures", name, got, delay, failures)
		}
		r.due(t, runID)
	}

	own := r.tracking.Poll
	expect("401", own, trackcontract.ErrAccessRefused, refused, respond(401, map[string]any{"code": "UNAUTHORIZED"}))
	expect("403", own, trackcontract.ErrAccessRefused, refused, respond(403, map[string]any{"code": "FORBIDDEN"}))
	expect("route absent", own, trackcontract.ErrAccessRefused, refused, respond(404, map[string]any{"detail": "Not Found"}))
	expect("429", own, nil, unreadable, respond(429, map[string]any{"code": "RATE_LIMITED"}))
	expect("500", restarted.Poll, nil, unreadable, respond(500, map[string]any{"code": "INTERNAL_ERROR"}))
	expect("503", restarted.Poll, nil, unreadable, respond(503, map[string]any{"code": "UNAVAILABLE"}))
	expect("not a status", own, nil, unreadable, respond(200, map[string]any{"jobId": "job"}))
	expect("unknown status", own, nil, unreadable, reports(inStatus("PAUSED")))
	expect("completed without a result", own, nil, unreadable, reports(inStatus("COMPLETED")))
	expect("lost connection", own, nil, unreadable,
		func(w http.ResponseWriter, _ *http.Request, _ map[string]any) bool {
			return disconnect(w, analyticsCall{})
		})
	expect("timeout", impatient.Poll, nil, unreadable,
		func(_ http.ResponseWriter, req *http.Request, _ map[string]any) bool {
			select {
			case <-req.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return true
		})

	// The delay stops growing and the failures have no limit.
	r.exec(t, `UPDATE trading_analysis_dispatches SET poll_failures=1000 WHERE run_id=$1`, runID)
	failures = 1000
	expect("capped", restarted.Poll, nil, unreadable, respond(500, map[string]any{}))

	r.compute.observeWith(nil)
	r.poll(t, nil)
	if got := r.tracked(t, runID); got.failures != 0 || got.waiting != "" || got.delay != 5 || !got.running() {
		t.Fatalf("answered = %+v", got)
	}
}

// APG-A06: a deletion of the source fails nothing, whichever commits first.
func TestAnalysisTrackingStopsAtADeletion(t *testing.T) {
	for name, scope := range scopeDeletions() {
		// The deletion commits while Compute is being asked, and the answer would have failed the Run.
		t.Run(name+" before the answer is stored", func(t *testing.T) {
			preparation := newPreparationDeletionRig(t)
			erase := scope.admit(t, preparation.analysisRig)
			r := trackingOn(t, submissionOn(t, preparation))
			runID := r.submitted(t, 0)
			job := r.tracked(t, runID).job
			r.compute.observeWith(func(w http.ResponseWriter, req *http.Request, stored map[string]any) bool {
				if _, err := erase(); err != nil {
					t.Error(err)
				}
				return reports(failedJob("RETRY_EXHAUSTED", false))(w, req, stored)
			})
			r.poll(t, nil)

			got := r.tracked(t, runID)
			if got.phase != "OBSOLETE" || !got.running() || got.job != job || got.leased || got.cancelDue {
				t.Fatalf("closed during the poll = %+v", got)
			}
			r.due(t, runID)
			r.nothingDue(t)
		})

		// An answer is stored first, and the next poll finds the source closed and asks nothing.
		t.Run(name+" after an answer is stored", func(t *testing.T) {
			preparation := newPreparationDeletionRig(t)
			erase := scope.admit(t, preparation.analysisRig)
			r := trackingOn(t, submissionOn(t, preparation))
			runID := r.submitted(t, 0)
			job := r.tracked(t, runID).job
			r.compute.observeWith(reports(inStatus("RUNNING")))
			r.poll(t, nil)
			if _, err := erase(); err != nil {
				t.Fatal(err)
			}
			r.due(t, runID)
			r.poll(t, nil)

			got := r.tracked(t, runID)
			if got.phase != "OBSOLETE" || !got.running() || got.job != job || got.leased {
				t.Fatalf("closed before the poll = %+v", got)
			}
			if asked := r.compute.polled(); len(asked) != 1 {
				t.Fatal("status calls", asked)
			}
		})
	}
}

func TestAnalysisTrackingSettingsAreChecked(t *testing.T) {
	r := newTrackingRig(t)
	for name, change := range map[string]func(*bootstrap.AnalysisTrackingSettings){
		"short lease":        func(s *bootstrap.AnalysisTrackingSettings) { s.PollLease = 59 * time.Second },
		"negative timeout":   func(s *bootstrap.AnalysisTrackingSettings) { s.RequestTimeout = -time.Second },
		"negative interval":  func(s *bootstrap.AnalysisTrackingSettings) { s.PollInterval = -time.Second },
		"plain HTTP":         func(s *bootstrap.AnalysisTrackingSettings) { s.ComputeOrigin = "http://compute.internal" },
		"origin with a path": func(s *bootstrap.AnalysisTrackingSettings) { s.ComputeOrigin = "https://compute.internal/v1" },
		"no credential":      func(s *bootstrap.AnalysisTrackingSettings) { s.Credential = nil },
	} {
		settings := bootstrap.AnalysisTrackingSettings{
			ComputeOrigin: r.server.URL, Credential: r.settings.Credential,
		}
		change(&settings)
		built, err := bootstrap.NewAnalysisTracking(r.pool, r.runner, r.preparation, r.grants, settings)
		if !errors.Is(err, trackcontract.ErrInvalidArgument) || built != nil {
			t.Error(name, err)
		}
	}
	valid := bootstrap.AnalysisTrackingSettings{ComputeOrigin: r.server.URL, Credential: r.settings.Credential}
	if built, err := bootstrap.NewAnalysisTracking(r.pool, r.runner, nil, r.grants, valid); built != nil ||
		!errors.Is(err, trackcontract.ErrInvalidArgument) {
		t.Error("no preparation", err)
	}
	if built, err := bootstrap.NewAnalysisTracking(r.pool, r.runner, r.preparation, nil, valid); built != nil ||
		!errors.Is(err, trackcontract.ErrInvalidArgument) {
		t.Error("no grants", err)
	}
}
