package importcreate_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// Core columns a poll outcome writes beyond the submit ones.
const pollSchema = `
ALTER TABLE trading_normalization_dispatches ADD COLUMN IF NOT EXISTS poll_failure_count integer NOT NULL DEFAULT 0;
ALTER TABLE trading_normalization_dispatches ADD COLUMN IF NOT EXISTS retry_of_dispatch_id uuid REFERENCES trading_normalization_dispatches(id);
CREATE UNIQUE INDEX IF NOT EXISTS trading_normalization_active_dispatch_uq ON trading_normalization_dispatches(run_id)
    WHERE status IN ('PENDING','SUBMITTED');
ALTER TABLE trading_import_sessions ADD COLUMN IF NOT EXISTS rejected_at timestamptz;
ALTER TABLE trading_source_artifacts ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 0;`

type fakeJob struct {
	status, action, token, failure string
	revision                       int
	deadline                       time.Time
	// change edits the status reply before it is sent.
	change func(map[string]any)
}

// fakeJobs holds one job per accepted create and applies grant updates the way the contract describes.
type fakeJobs struct {
	compute *fakeCompute
	mu      sync.Mutex
	jobs    map[string]*fakeJob
	updates []sentCreate
	// statusReply and updateReply may answer instead of the default by returning true.
	statusReply, updateReply func(http.ResponseWriter) bool
}

// create returns the request that opened the job.
func (f *fakeJobs) create(jobID string) (sentCreate, bool) {
	for _, create := range f.compute.requests() {
		if "job-"+create.key[:8] == jobID {
			return create, true
		}
	}
	return sentCreate{}, false
}

func (f *fakeJobs) job(jobID string) *fakeJob {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.jobs[jobID] == nil {
		create, _ := f.create(jobID)
		token, _ := create.body["attemptToken"].(string)
		f.jobs[jobID] = &fakeJob{status: "RUNNING", action: "NONE", token: token}
	}
	return f.jobs[jobID]
}

func (f *fakeJobs) sentUpdates() []sentCreate {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentCreate(nil), f.updates...)
}

func (f *fakeJobs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/trading-review/normalization-jobs/")
	jobID, isUpdate := strings.CutSuffix(path, "/grant-updates")
	create, found := f.create(jobID)
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	job := f.job(jobID)
	w.Header().Set("Content-Type", "application/json")

	if isUpdate {
		update := sentCreate{key: r.Header.Get("Idempotency-Key")}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &update.body)
		f.mu.Lock()
		f.updates = append(f.updates, update)
		reply := f.updateReply
		f.mu.Unlock()
		if reply != nil && reply(w) {
			return
		}
		job.token, _ = update.body["nextAttemptToken"].(string)
		job.revision++
		job.action, job.deadline = "NONE", time.Time{}
		_ = json.NewEncoder(w).Encode(map[string]any{"jobId": jobID, "grantRevision": job.revision})
		return
	}

	if f.statusReply != nil && f.statusReply(w) {
		return
	}
	identity := create.body["inputIdentity"].(map[string]any)
	status := map[string]any{
		"jobId": jobID, "coreLogicalJobId": create.body["coreLogicalJobId"],
		"coreNormalizationRunId": create.body["coreNormalizationRunId"], "status": job.status,
		"attemptToken": job.token, "deletionGeneration": create.body["deletionGeneration"], "grantRevision": job.revision,
		"expectedInputSetHash":     create.body["expectedInputSetHash"],
		"hashSpecificationVersion": identity["hashSpecificationVersion"], "targetVersionSet": identity["targetVersionSet"],
		"resultSchemaVersion":            create.body["resultSchemaVersion"],
		"resultHashSpecificationVersion": create.body["resultHashSpecificationVersion"],
	}
	if job.status == "PENDING" || job.status == "RUNNING" {
		status["grantAction"] = job.action
		status["grantRefreshDeadlineAt"] = nil
		if !job.deadline.IsZero() {
			status["grantRefreshDeadlineAt"] = job.deadline.Format(time.RFC3339Nano)
		}
	}
	if job.failure != "" {
		status["failure"] = map[string]any{"code": job.failure, "message": "safe", "retryable": false}
	}
	if job.change != nil {
		job.change(status)
	}
	_ = json.NewEncoder(w).Encode(status)
}

type pollRig struct {
	dispatchRig
	jobs *fakeJobs
	poll func(context.Context) (bool, error)
}

// newPollRig submits the admitted Run, so its job is ready to poll.
func newPollRig(t *testing.T, prepare ...func(*testing.T, dispatchRig)) pollRig {
	t.Helper()
	return newPollRigAdmitting(t, domain.ResultPinV1, prepare...)
}

func newPollRigAdmitting(t *testing.T, pin domain.ResultPin, prepare ...func(*testing.T, dispatchRig)) pollRig {
	t.Helper()
	r := pollRig{dispatchRig: newDispatchRigAdmitting(t, pin)}
	for _, change := range prepare {
		change(t, r.dispatchRig)
	}
	if _, err := r.pool.Exec(r.ctx, pollSchema); err != nil {
		t.Fatal("prepare isolated poll schema:", err)
	}
	r.jobs = &fakeJobs{compute: r.compute, jobs: map[string]*fakeJob{}}
	r.compute.jobs = r.jobs

	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	poller, err := module.NewNormalizationPoller(r.runner, tradingrecord.NormalizationPollOptions{
		Grants: r.grants.Issue, ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: 5 * time.Second, Lease: 45 * time.Second, Interval: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(poller.Close)
	r.poll = poller.Tick

	r.mustTick(t, true)
	return r
}

func (r pollRig) mustPoll(t *testing.T, want bool) {
	t.Helper()
	handled, err := r.poll(r.ctx)
	if err != nil || handled != want {
		t.Fatalf("poll = %v, %v; want %v", handled, err, want)
	}
}

// current is the state of the newest dispatch with its Run and Session.
type pollState struct {
	dispatch, run, session, code, failure, action, job, token string
	retryable                                                 bool
	attempt, failures, dispatches, attempts                   int
}

func (r pollRig) current(t *testing.T) pollState {
	t.Helper()
	var s pollState
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.status,r.status,s.status,COALESCE(d.last_failure_code,''),COALESCE(s.failure_code,''),
       COALESCE(s.failure_user_action,''),COALESCE(r.compute_job_id,''),r.attempt_token::text,
       COALESCE(s.failure_retryable,false),r.current_attempt,d.poll_failure_count,
       (SELECT count(*) FROM trading_normalization_dispatches),(SELECT count(*) FROM trading_normalization_attempts)
FROM trading_normalization_dispatches d JOIN trading_normalization_runs r ON r.id=d.run_id
JOIN trading_import_sessions s ON s.id=r.import_session_id ORDER BY d.created_at DESC,d.retry_of_dispatch_id NULLS LAST LIMIT 1`).
		Scan(&s.dispatch, &s.run, &s.session, &s.code, &s.failure, &s.action, &s.job, &s.token, &s.retryable,
			&s.attempt, &s.failures, &s.dispatches, &s.attempts); err != nil {
		t.Fatal(err)
	}
	return s
}

// next makes the job claimable again and polls it once.
func (r pollRig) next(t *testing.T) {
	t.Helper()
	r.due(t)
	r.mustPoll(t, true)
}

func TestPollWaitsForARunningJobAndStopsAtItsResult(t *testing.T) {
	r := newPollRig(t)
	// Polling and grant recovery continue while new creates are paused.
	r.exec(t, `UPDATE trading_normalization_transition SET paused=true`)
	r.next(t)
	if got := r.current(t); got.dispatch != "SUBMITTED" || got.run != "SUBMITTED" || got.failures != 0 {
		t.Fatalf("%+v", got)
	}
	r.mustPoll(t, false)

	job := r.current(t).job
	r.jobs.job(job).status = "COMPLETED"
	r.next(t)
	if got := r.current(t); got.dispatch != "RESULT_READY" || got.run != "RESULT_READY" || got.session != "VALIDATING" {
		t.Fatalf("%+v", got)
	}
	r.due(t)
	r.mustPoll(t, false)
}

func TestPollStartsARetryAttemptOnTheSameJob(t *testing.T) {
	r := newPollRig(t)
	before := r.current(t)
	job := r.jobs.job(before.job)
	job.action, job.deadline = "START_RETRY_ATTEMPT", time.Now().Add(time.Minute)
	r.next(t)

	got := r.current(t)
	if got.attempt != 2 || got.token == before.token || got.job != before.job || got.attempts != 2 || got.dispatch != "SUBMITTED" {
		t.Fatalf("%+v", got)
	}
	updates := r.jobs.sentUpdates()
	if len(updates) != 1 || updates[0].body["mode"] != "START_RETRY_ATTEMPT" ||
		updates[0].body["expectedAttemptToken"] != before.token || updates[0].body["nextAttemptToken"] != got.token ||
		updates[0].body["expectedGrantRevision"] != float64(0) || len(updates[0].body) != 8 {
		t.Fatalf("%+v", updates)
	}
	for _, item := range updates[0].body["artifactAccessGrants"].([]any) {
		uri, err := url.Parse(item.(map[string]any)["accessUri"].(string))
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		r.grants.Redemption.ServeHTTP(response, httptest.NewRequest(http.MethodGet, uri.Path, nil))
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), r.payload) {
			t.Fatal("grant of the new attempt is not redeemable", response.Code)
		}
	}

	r.next(t)
	if n := len(r.jobs.sentUpdates()); n != 1 {
		t.Fatal("an applied update was sent again", n)
	}
}

func TestPollReplacesQueuedGrantsForTheSameToken(t *testing.T) {
	r := newPollRig(t)
	before := r.current(t)
	job := r.jobs.job(before.job)
	job.status, job.action, job.deadline = "PENDING", "REPLACE_QUEUED_GRANTS", time.Now().Add(time.Minute)
	r.next(t)

	updates := r.jobs.sentUpdates()
	if got := r.current(t); got.attempt != 1 || got.token != before.token || len(updates) != 1 ||
		updates[0].body["nextAttemptToken"] != before.token {
		t.Fatalf("%+v %+v", got, updates)
	}
}

func TestPollRepeatsALostGrantUpdateWithoutAnotherAttempt(t *testing.T) {
	r := newPollRig(t)
	job := r.jobs.job(r.current(t).job)
	job.action, job.deadline = "START_RETRY_ATTEMPT", time.Now().Add(time.Minute)
	r.jobs.updateReply = func(http.ResponseWriter) bool { panic(http.ErrAbortHandler) }
	r.next(t)
	first := r.current(t)

	r.jobs.updateReply = nil
	r.next(t)
	got := r.current(t)
	updates := r.jobs.sentUpdates()
	if got.attempt != 2 || got.token != first.token || len(updates) != 2 || updates[0].key == updates[1].key ||
		updates[1].body["nextAttemptToken"] != first.token || job.token != first.token {
		t.Fatalf("%+v %+v", got, updates)
	}
}

func TestPollCreatesANewJobAfterARetryableFailure(t *testing.T) {
	r := newPollRig(t)
	before := r.current(t)
	job := r.jobs.job(before.job)
	// The update is lost, so Compute ends the job under the previous token.
	job.action, job.deadline = "START_RETRY_ATTEMPT", time.Now().Add(time.Minute)
	r.jobs.updateReply = func(http.ResponseWriter) bool { panic(http.ErrAbortHandler) }
	r.next(t)
	job.status, job.failure = "FAILED", "GRANT_REFRESH_DEADLINE_EXCEEDED"
	r.next(t)

	got := r.current(t)
	if got.dispatch != "PENDING" || got.run != "DISPATCH_PENDING" || got.job != "" || got.attempt != 3 ||
		got.dispatches != 2 || got.attempts != 3 || got.token == before.token {
		t.Fatalf("%+v", got)
	}
	var old, category string
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.status,a.result_category FROM trading_normalization_dispatches d
JOIN trading_normalization_attempts a ON a.run_id=d.run_id AND a.attempt_number=2 WHERE d.retry_of_dispatch_id IS NULL`).
		Scan(&old, &category); err != nil || old != "TERMINAL_FAILURE" || category != "RETRY_WAIT" {
		t.Fatal(old, category, err)
	}

	r.due(t)
	r.mustTick(t, true)
	sent := r.compute.requests()
	if len(sent) != 2 || sent[1].key == sent[0].key || sent[1].body["attemptToken"] != got.token ||
		sent[1].body["coreLogicalJobId"] == sent[0].body["coreLogicalJobId"] ||
		sent[1].body["coreNormalizationRunId"] != sent[0].body["coreNormalizationRunId"] {
		t.Fatalf("%+v", sent)
	}
	r.next(t)
	if got := r.current(t); got.dispatch != "SUBMITTED" || got.job == before.job {
		t.Fatalf("%+v", got)
	}
}

func TestPollFailsTheRunWhenJobRetriesAreSpent(t *testing.T) {
	r := newPollRig(t)
	for range 10 {
		job := r.jobs.job(r.current(t).job)
		job.status, job.failure = "FAILED", "TEMPORARY_DEPENDENCY_FAILURE"
		r.next(t)
		if r.current(t).session != "VALIDATING" {
			break
		}
		r.due(t)
		r.mustTick(t, true)
	}
	got := r.current(t)
	if got.session != "PROCESSING_FAILED" || got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || !got.retryable ||
		got.action != "RETRY" || got.run != "TERMINAL_FAILURE" || got.dispatches != 5 || got.attempt != 5 {
		t.Fatalf("%+v", got)
	}
}

func TestPollRejectsTheSessionForASourceFailure(t *testing.T) {
	r := newPollRig(t)
	job := r.jobs.job(r.current(t).job)
	job.status, job.failure = "FAILED", "REQUIRED_COLUMN_MISSING"
	r.next(t)

	got := r.current(t)
	if got.session != "REJECTED" || got.failure != "REQUIRED_COLUMN_MISSING" || got.action != "NONE" || got.retryable ||
		got.dispatch != "TERMINAL_FAILURE" || got.run != "TERMINAL_FAILURE" {
		t.Fatalf("%+v", got)
	}
	var pinned int
	if err := r.pool.QueryRow(r.ctx, `
SELECT count(*) FROM trading_source_artifacts a JOIN trading_import_sessions s ON s.id=a.import_session_id
WHERE a.raw_expires_at=s.rejected_at+interval '24 hours'`).Scan(&pinned); err != nil || pinned != 2 {
		t.Fatal("raw retention was not restarted", pinned, err)
	}
}

func TestPollEndsTheRunForOtherTerminalJobs(t *testing.T) {
	for name, tc := range map[string]struct{ status, code, want string }{
		"operational": {"FAILED", "RESULT_PAYLOAD_LIMIT_EXCEEDED", "RESULT_PAYLOAD_LIMIT_EXCEEDED"},
		"unknown":     {"FAILED", "SOMETHING_NEW", "INTERNAL_ERROR"},
		"cancelled":   {"CANCELLED", "", "INTERNAL_ERROR"},
		"new status":  {"PAUSED", "", "INTERNAL_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPollRig(t)
			job := r.jobs.job(r.current(t).job)
			job.status, job.failure = tc.status, tc.code
			r.next(t)
			if got := r.current(t); got.session != "PROCESSING_FAILED" || got.failure != tc.want ||
				got.action != "WAIT_FOR_RECOVERY" || got.dispatches != 1 {
				t.Fatalf("%+v", got)
			}
		})
	}
}

func TestPollNeverAcceptsAnotherIdentityOrAttempt(t *testing.T) {
	for name, change := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"input hash": {func(s map[string]any) { s["expectedInputSetHash"] = strings.Repeat("0", 64) }, "INTERNAL_ERROR"},
		"version set": {func(s map[string]any) {
			s["targetVersionSet"] = map[string]any{"versionSetHash": strings.Repeat("0", 64)}
		}, "INTERNAL_ERROR"},
		"generation": {func(s map[string]any) { s["deletionGeneration"] = 7 }, "INTERNAL_ERROR"},
		"logical id": {func(s map[string]any) { s["coreLogicalJobId"] = "other" }, "INTERNAL_ERROR"},
		"result pin": {func(s map[string]any) { s["resultSchemaVersion"] = "OTHER" }, "RESULT_VERSION_PIN_MISMATCH"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newPollRig(t)
			job := r.jobs.job(r.current(t).job)
			job.status, job.change = "COMPLETED", change.edit
			r.next(t)
			if got := r.current(t); got.run != "TERMINAL_FAILURE" || got.failure != change.want {
				t.Fatalf("%+v", got)
			}
		})
	}

	r := newPollRig(t)
	job := r.jobs.job(r.current(t).job)
	job.status, job.token = "COMPLETED", "00000000-0000-4000-8000-0000000000ff"
	r.next(t)
	if got := r.current(t); got.dispatch != "SUBMITTED" || got.session != "VALIDATING" {
		t.Fatalf("a result of another attempt advanced the Run: %+v", got)
	}
}

func TestPollCountsUnavailableRepliesAndFailsWhenSpent(t *testing.T) {
	r := newPollRig(t)
	r.jobs.statusReply = func(w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	r.next(t)
	if got := r.current(t); got.failures != 1 || got.code != "TEMPORARY_DEPENDENCY_FAILURE" || got.dispatch != "SUBMITTED" {
		t.Fatalf("%+v", got)
	}

	// One good reply clears the count.
	r.jobs.statusReply = nil
	r.next(t)
	if got := r.current(t); got.failures != 0 {
		t.Fatalf("%+v", got)
	}

	r.jobs.statusReply = func(w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	for range 5 {
		r.next(t)
	}
	if got := r.current(t); got.session != "PROCESSING_FAILED" || got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || !got.retryable {
		t.Fatalf("%+v", got)
	}
}

func TestPollSendsNoUpdateAfterTheDeadlineOrBudget(t *testing.T) {
	r := newPollRig(t)
	job := r.jobs.job(r.current(t).job)
	job.action, job.deadline = "START_RETRY_ATTEMPT", time.Now().Add(-time.Second)
	r.next(t)
	if got := r.current(t); got.attempt != 1 || got.session != "VALIDATING" || len(r.jobs.sentUpdates()) != 0 {
		t.Fatalf("an update was prepared after the deadline: %+v", got)
	}

	r.exec(t, `UPDATE trading_normalization_runs SET current_attempt=5`)
	job.deadline = time.Now().Add(time.Minute)
	r.next(t)
	if got := r.current(t); got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || len(r.jobs.sentUpdates()) != 0 {
		t.Fatalf("%+v", got)
	}

	// Past the Run's time budget, queued grants are not replaced either.
	old := newPollRig(t)
	old.exec(t, `UPDATE trading_normalization_runs SET created_at=created_at-interval '30 days'`)
	queued := old.jobs.job(old.current(t).job)
	queued.status, queued.action, queued.deadline = "PENDING", "REPLACE_QUEUED_GRANTS", time.Now().Add(time.Minute)
	old.next(t)
	if got := old.current(t); got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || len(old.jobs.sentUpdates()) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestPollSeparatesAnExpiredSourceFromAMissingObjectOnUpdate(t *testing.T) {
	r := newPollRig(t)
	job := r.jobs.job(r.current(t).job)
	job.action, job.deadline = "START_RETRY_ATTEMPT", time.Now().Add(time.Minute)
	path := filepath.Join(r.root, filepath.FromSlash(r.key))
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	r.next(t)
	if got := r.current(t); got.session != "VALIDATING" || got.dispatch != "SUBMITTED" || len(r.jobs.sentUpdates()) != 0 {
		t.Fatalf("missing object: %+v", got)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}

	r.exec(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second' WHERE id=800`)
	r.next(t)
	if got := r.current(t); got.failure != "SOURCE_ARTIFACT_EXPIRED" || got.action != "REUPLOAD_REQUIRED" {
		t.Fatalf("expired: %+v", got)
	}
}

func TestPollStoresNothingFromAClaimThatLostItsLeaseOrScope(t *testing.T) {
	r := newPollRig(t)
	other := "00000000-0000-4000-8000-00000000000a"
	r.jobs.statusReply = func(http.ResponseWriter) bool {
		r.exec(t, `UPDATE trading_normalization_dispatches SET lease_owner=$1::uuid,lease_expires_at=now()+interval '1 minute'`, other)
		return false
	}
	r.jobs.job(r.current(t).job).status = "COMPLETED"
	r.next(t)
	if got := r.current(t); got.dispatch != "SUBMITTED" || got.run != "SUBMITTED" {
		t.Fatalf("a stale claim wrote: %+v", got)
	}

	r.jobs.statusReply = func(http.ResponseWriter) bool {
		r.exec(t, `UPDATE trading_books SET status='DELETION_PENDING'`)
		return false
	}
	r.next(t)
	if got := r.current(t); got.dispatch != "OBSOLETE" || got.run != "OBSOLETE" || got.failure != "" {
		t.Fatalf("%+v", got)
	}
}
