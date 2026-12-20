package importcreate_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// Core V3 columns a submit outcome writes beyond the admission ones.
const dispatchOutcomeSchema = `
ALTER TABLE trading_normalization_attempts ADD COLUMN IF NOT EXISTS completed_at timestamptz;
ALTER TABLE trading_normalization_attempts ADD COLUMN IF NOT EXISTS result_category varchar(30);
ALTER TABLE trading_normalization_attempts ADD COLUMN IF NOT EXISTS safe_failure_code varchar(80);
ALTER TABLE trading_normalization_attempts ADD COLUMN IF NOT EXISTS compute_job_id varchar(160);`

type sentCreate struct {
	key  string
	body map[string]any
}

// fakeCompute accepts creates the way the contract describes: one job per Idempotency-Key.
type fakeCompute struct {
	mu   sync.Mutex
	sent []sentCreate
	// jobs serves the status and grant update calls of accepted jobs.
	jobs http.Handler
	// reply may answer instead of the default acceptance by returning true.
	reply func(http.ResponseWriter, sentCreate) bool
}

func (f *fakeCompute) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.jobs != nil && r.URL.Path != "/trading-review/normalization-jobs" {
		f.jobs.ServeHTTP(w, r)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	create := sentCreate{key: r.Header.Get("Idempotency-Key")}
	_ = json.Unmarshal(raw, &create.body)
	f.mu.Lock()
	f.sent = append(f.sent, create)
	reply := f.reply
	f.mu.Unlock()
	if reply != nil && reply(w, create) {
		return
	}
	accept(w, create)
}

func accept(w http.ResponseWriter, create sentCreate) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jobId": "job-" + create.key[:8], "coreLogicalJobId": create.body["coreLogicalJobId"],
		"coreNormalizationRunId":         create.body["coreNormalizationRunId"],
		"resultSchemaVersion":            create.body["resultSchemaVersion"],
		"resultHashSpecificationVersion": create.body["resultHashSpecificationVersion"],
	})
}

func (f *fakeCompute) requests() []sentCreate {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentCreate(nil), f.sent...)
}

func (f *fakeCompute) answer(reply func(http.ResponseWriter, sentCreate) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = reply
}

type dispatchRig struct {
	grantRig
	compute *fakeCompute
	server  *httptest.Server
	tick    func(context.Context) (bool, error)
}

func newDispatchRig(t *testing.T) dispatchRig {
	t.Helper()
	return newDispatchRigAdmitting(t, domain.ResultPinV1)
}

func newDispatchRigAdmitting(t *testing.T, pin domain.ResultPin) dispatchRig {
	t.Helper()
	r := dispatchRig{grantRig: newGrantRigAdmitting(t, pin), compute: &fakeCompute{}}
	if _, err := r.pool.Exec(r.ctx, dispatchOutcomeSchema); err != nil {
		t.Fatal("prepare isolated dispatch schema:", err)
	}
	server := httptest.NewTLSServer(r.compute)
	t.Cleanup(server.Close)
	r.server = server
	r.tick = r.newTick(t)
	return r
}

// newTick builds one more dispatcher instance against the same database and Compute.
func (r dispatchRig) newTick(t *testing.T) func(context.Context) (bool, error) {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())

	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := module.NewNormalizationDispatcher(r.runner, tradingrecord.NormalizationDispatchOptions{
		Grants: r.grants.Issue, ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: 5 * time.Second, Lease: 45 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dispatcher.Close)
	return dispatcher.Tick
}

func (r dispatchRig) mustTick(t *testing.T, want bool) {
	t.Helper()
	handled, err := r.tick(r.ctx)
	if err != nil || handled != want {
		t.Fatalf("tick = %v, %v; want %v", handled, err, want)
	}
}

type dispatchState struct {
	dispatch, run, session, code, failure, action, job string
	retryable, started, leased                         bool
	attempts                                           int
}

func (r dispatchRig) state(t *testing.T) dispatchState {
	t.Helper()
	var s dispatchState
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.status,r.status,s.status,COALESCE(d.last_failure_code,''),COALESCE(s.failure_code,''),
       COALESCE(s.failure_user_action,''),COALESCE(r.compute_job_id,''),COALESCE(s.failure_retryable,false),
       d.create_started_at IS NOT NULL,d.lease_owner IS NOT NULL,d.attempt_count
FROM trading_normalization_dispatches d JOIN trading_normalization_runs r ON r.id=d.run_id
JOIN trading_import_sessions s ON s.id=r.import_session_id`).
		Scan(&s.dispatch, &s.run, &s.session, &s.code, &s.failure, &s.action, &s.job, &s.retryable,
			&s.started, &s.leased, &s.attempts); err != nil {
		t.Fatal(err)
	}
	return s
}

// due makes the dispatch claimable now, standing in for the passage of the backoff and lease.
func (r dispatchRig) due(t *testing.T) {
	t.Helper()
	r.exec(t, `UPDATE trading_normalization_dispatches SET next_attempt_at=now()-interval '1 second',
lease_expires_at=CASE WHEN lease_owner IS NULL THEN NULL ELSE now()-interval '1 second' END`)
}

// semantic drops what Compute excludes from the create fingerprint.
func semantic(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var copied map[string]any
	if err := json.Unmarshal(raw, &copied); err != nil {
		t.Fatal(err)
	}
	for _, grant := range copied["artifactAccessGrants"].([]any) {
		delete(grant.(map[string]any), "accessUri")
		delete(grant.(map[string]any), "expiresAt")
	}
	return copied
}

func TestDispatchSubmitsTheAdmittedRunWithRedeemableGrants(t *testing.T) {
	r := newDispatchRig(t)
	r.mustTick(t, true)

	got := r.state(t)
	if got.dispatch != "SUBMITTED" || got.run != "SUBMITTED" || got.session != "VALIDATING" || got.leased ||
		got.attempts != 1 || got.job == "" || got.code != "" {
		t.Fatalf("%+v", got)
	}
	var attemptJob, event string
	if err := r.pool.QueryRow(r.ctx, `SELECT compute_job_id FROM trading_normalization_attempts`).Scan(&attemptJob); err != nil ||
		attemptJob != got.job {
		t.Fatal("attempt binding", attemptJob, err)
	}
	if err := r.pool.QueryRow(r.ctx, `SELECT event FROM trading_normalization_audit ORDER BY id DESC LIMIT 1`).Scan(&event); err != nil ||
		event != "COMPUTE_SUBMITTED" {
		t.Fatal(event, err)
	}

	sent := r.compute.requests()
	var computeKey, runID, fingerprint string
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.compute_key,r.id::text,r.input_fingerprint FROM trading_normalization_dispatches d
JOIN trading_normalization_runs r ON r.id=d.run_id`).Scan(&computeKey, &runID, &fingerprint); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].key != computeKey || sent[0].body["coreNormalizationRunId"] != runID ||
		sent[0].body["expectedInputSetHash"] != fingerprint || sent[0].body["attemptToken"] != r.command.AttemptToken {
		t.Fatalf("create %+v", sent)
	}

	// Compute's part: fetch every granted artifact once.
	grants := sent[0].body["artifactAccessGrants"].([]any)
	if len(grants) != 2 {
		t.Fatal(grants)
	}
	for _, item := range grants {
		uri, err := url.Parse(item.(map[string]any)["accessUri"].(string))
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		r.grants.Redemption.ServeHTTP(response, httptest.NewRequest(http.MethodGet, uri.Path, nil))
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), r.payload) {
			t.Fatal("grant of the create is not redeemable", response.Code)
		}
	}

	r.mustTick(t, false)
}

func TestDispatchReconcilesALostReplyWithTheSameCreate(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool { panic(http.ErrAbortHandler) })
	r.mustTick(t, true)

	got := r.state(t)
	if got.dispatch != "PENDING" || got.run != "DISPATCH_PENDING" || got.session != "VALIDATING" ||
		got.code != "CREATE_OUTCOME_UNKNOWN" || !got.started || got.leased {
		t.Fatalf("%+v", got)
	}

	r.compute.answer(nil)
	r.due(t)
	r.mustTick(t, true)

	sent := r.compute.requests()
	if len(sent) != 2 || sent[0].key != sent[1].key {
		t.Fatal("the replay did not reuse the key", len(sent))
	}
	if !reflect.DeepEqual(semantic(t, sent[0].body), semantic(t, sent[1].body)) {
		t.Fatalf("the replay changed the create:\n%v\n%v", sent[0].body, sent[1].body)
	}
	if got := r.state(t); got.dispatch != "SUBMITTED" || got.run != "SUBMITTED" || got.code != "" || got.attempts != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestDispatchHoldsAnUnresolvedCreateWhenTheBudgetIsSpent(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool { panic(http.ErrAbortHandler) })
	for range 5 {
		r.mustTick(t, true)
		r.due(t)
	}

	got := r.state(t)
	if got.code != "CREATE_OUTCOME_HELD" || got.dispatch != "PENDING" || got.run != "DISPATCH_PENDING" ||
		got.session != "VALIDATING" || !got.started {
		t.Fatalf("an unresolved create was ended or released: %+v", got)
	}
	r.mustTick(t, false)
	if n := len(r.compute.requests()); n != 5 {
		t.Fatal("creates", n)
	}
}

func TestDispatchRecoversAClaimThatStoppedDuringTheSend(t *testing.T) {
	r := newDispatchRig(t)
	ctx, cancel := context.WithCancel(r.ctx)
	release := make(chan struct{})
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool {
		cancel()
		<-release
		return true
	})
	handled, err := r.tick(ctx)
	close(release)
	if !handled || !errors.Is(err, context.Canceled) {
		t.Fatal(handled, err)
	}
	if got := r.state(t); !got.leased || !got.started || got.dispatch != "PENDING" {
		t.Fatalf("%+v", got)
	}

	// The lease still protects the stopped claim.
	r.compute.answer(nil)
	r.mustTick(t, false)

	r.due(t)
	r.mustTick(t, true)
	sent := r.compute.requests()
	if got := r.state(t); got.dispatch != "SUBMITTED" || len(sent) != 2 || sent[0].key != sent[1].key {
		t.Fatalf("%+v %d", got, len(sent))
	}
}

// Two instances stand for two Workers, and each is ticked concurrently to show that one instance never takes
// more than its two connections.
func TestDispatchSendsOneCreateForConcurrentWorkers(t *testing.T) {
	r := newDispatchRig(t)
	other := r.newTick(t)
	var wait sync.WaitGroup
	failures := make(chan error, 16)
	for i := range 16 {
		tick := r.tick
		if i%2 == 1 {
			tick = other
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
			defer cancel()
			_, err := tick(ctx)
			failures <- err
		}()
	}
	wait.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := r.state(t); got.dispatch != "SUBMITTED" || got.attempts != 1 || len(r.compute.requests()) != 1 {
		t.Fatalf("%+v %d", got, len(r.compute.requests()))
	}
}

func TestDispatchLeavesAResultPairItCannotSubmit(t *testing.T) {
	r := newDispatchRig(t)
	setPair := func(version string) {
		for _, table := range []string{"trading_normalization_runs", "trading_normalization_dispatches"} {
			r.exec(t, `UPDATE `+table+` SET result_schema_version=$1,result_hash_specification_version=$2`,
				"TRADING_NORMALIZATION_RESULT_"+version, "TRADING_NORMALIZATION_RESULT_HASH_"+version)
		}
	}
	untouched := func(started bool) {
		t.Helper()
		r.mustTick(t, false)
		got := r.state(t)
		if got.dispatch != "PENDING" || got.run != "DISPATCH_PENDING" || got.session != "VALIDATING" || got.leased ||
			got.started != started || got.attempts != 0 || got.code != "" || got.failure != "" ||
			len(r.compute.requests()) != 0 {
			t.Fatalf("%+v %d", got, len(r.compute.requests()))
		}
	}

	setPair("V3")
	untouched(false)

	// A create another Worker already started is not reconciled or held by this one either.
	r.exec(t, `UPDATE trading_normalization_dispatches SET create_started_at=now()`)
	untouched(true)

	setPair("V1")
	r.mustTick(t, true)
	if got := r.state(t); got.dispatch != "SUBMITTED" || got.run != "SUBMITTED" {
		t.Fatalf("%+v", got)
	}
}

func TestDispatchStoresNothingFromAClaimThatLostItsLease(t *testing.T) {
	r := newDispatchRig(t)
	other := "00000000-0000-4000-8000-00000000000a"
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool {
		r.exec(t, `UPDATE trading_normalization_dispatches SET lease_owner=$1::uuid,lease_expires_at=now()+interval '1 minute'`, other)
		return false
	})
	r.mustTick(t, true)

	var owner string
	if err := r.pool.QueryRow(r.ctx, `SELECT lease_owner::text FROM trading_normalization_dispatches`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if got := r.state(t); owner != other || got.dispatch != "PENDING" || got.run != "DISPATCH_PENDING" || got.job != "" {
		t.Fatalf("a stale claim wrote: %+v %s", got, owner)
	}
}

func TestDispatchDoesNotBindAJobAfterTheScopeClosed(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool {
		r.exec(t, `UPDATE trading_books SET status='DELETION_PENDING'`)
		return false
	})
	r.mustTick(t, true)

	if got := r.state(t); got.dispatch != "OBSOLETE" || got.run != "OBSOLETE" || got.job != "" || got.failure != "" {
		t.Fatalf("%+v", got)
	}
}

func TestRawOnlyDeleteCommitsWhileACreateIsInFlight(t *testing.T) {
	r := newDispatchRig(t)
	deleteRaw := r.withRawDelete(t)
	var deleted error
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool {
		// No parent lock is held across the send, so the admission does not wait for the Worker.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, deleted = deleteRaw(ctx, rawDeleteCommand(), 1, rawDeleteRequestID)
		return false
	})
	r.mustTick(t, true)

	if deleted != nil {
		t.Fatal(deleted)
	}
	if got := r.state(t); got.dispatch != "OBSOLETE" || got.run != "OBSOLETE" || got.job != "" ||
		got.failure != "SOURCE_ARTIFACT_DELETED" {
		t.Fatalf("%+v", got)
	}
}

func TestDispatchSchedulesACapacityRefusalAndFailsWhenSpent(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(w http.ResponseWriter, _ sentCreate) bool {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":"TRADING_REVIEW_CAPACITY_EXCEEDED"}`)
		return true
	})
	r.mustTick(t, true)
	got := r.state(t)
	if got.run != "RETRY_WAIT" || got.started || got.leased || got.session != "VALIDATING" {
		t.Fatalf("%+v", got)
	}
	r.mustTick(t, false)

	for range 4 {
		r.due(t)
		r.mustTick(t, true)
	}
	got = r.state(t)
	if got.dispatch != "TERMINAL_FAILURE" || got.run != "TERMINAL_FAILURE" || got.session != "PROCESSING_FAILED" ||
		got.failure != "TEMPORARY_DEPENDENCY_FAILURE" || got.action != "RETRY" || !got.retryable {
		t.Fatalf("%+v", got)
	}
	var category string
	if err := r.pool.QueryRow(r.ctx, `SELECT result_category FROM trading_normalization_attempts`).Scan(&category); err != nil ||
		category != "TERMINAL_FAILURE" {
		t.Fatal(category, err)
	}
}

func TestDispatchFailsTheSessionOnADefiniteRefusal(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(w http.ResponseWriter, _ sentCreate) bool {
		w.WriteHeader(http.StatusUnauthorized)
		return true
	})
	r.mustTick(t, true)

	if got := r.state(t); got.session != "PROCESSING_FAILED" || got.failure != "INTERNAL_ERROR" ||
		got.action != "WAIT_FOR_RECOVERY" || got.retryable || got.run != "TERMINAL_FAILURE" {
		t.Fatalf("%+v", got)
	}
}

func TestDispatchSeparatesAnExpiredSourceFromAMissingObject(t *testing.T) {
	r := newDispatchRig(t)
	path := filepath.Join(r.root, filepath.FromSlash(r.key))
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	r.mustTick(t, true)
	if got := r.state(t); got.run != "RETRY_WAIT" || got.code != "SOURCE_ARTIFACT_MISSING" || got.session != "VALIDATING" || got.started {
		t.Fatalf("missing object: %+v", got)
	}

	for range 4 {
		r.due(t)
		r.mustTick(t, true)
	}
	if got := r.state(t); got.code != "SOURCE_ARTIFACT_MISSING_HELD" || got.session != "VALIDATING" || got.dispatch != "PENDING" {
		t.Fatalf("missing object past the budget: %+v", got)
	}
	r.due(t)
	r.mustTick(t, false)
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}

	expired := newDispatchRig(t)
	expired.exec(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second' WHERE id=800`)
	expired.mustTick(t, true)
	if got := expired.state(t); got.session != "PROCESSING_FAILED" || got.failure != "SOURCE_ARTIFACT_EXPIRED" ||
		got.action != "REUPLOAD_REQUIRED" {
		t.Fatalf("expired: %+v", got)
	}
	if len(r.compute.requests())+len(expired.compute.requests()) != 0 {
		t.Fatal("a create was sent without a readable source")
	}
}

func TestDispatchHonoursTheTransitionPause(t *testing.T) {
	r := newDispatchRig(t)
	r.exec(t, `UPDATE trading_normalization_transition SET paused=true`)
	r.mustTick(t, false)
	if got := r.state(t); got.attempts != 0 || got.started || len(r.compute.requests()) != 0 {
		t.Fatalf("a paused Worker claimed: %+v", got)
	}
	r.exec(t, `UPDATE trading_normalization_transition SET paused=false`)

	// A pause takes the exclusive lock, so it commits only after the in-flight create is recorded.
	arrived, release := make(chan struct{}), make(chan struct{})
	r.compute.answer(func(http.ResponseWriter, sentCreate) bool {
		close(arrived)
		<-release
		return false
	})
	ticked := make(chan error, 1)
	go func() {
		_, err := r.tick(r.ctx)
		ticked <- err
	}()
	<-arrived

	paused := make(chan error, 1)
	go func() {
		tx, err := r.pool.Begin(r.ctx)
		if err != nil {
			paused <- err
			return
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(r.ctx, `SELECT pg_advisory_xact_lock(hashtext(current_schema()), 28028)`); err != nil {
			paused <- err
			return
		}
		if _, err := tx.Exec(r.ctx, `UPDATE trading_normalization_transition SET paused=true`); err != nil {
			paused <- err
			return
		}
		paused <- tx.Commit(r.ctx)
	}()
	select {
	case err := <-paused:
		t.Fatal("the pause did not wait for the create:", err)
	case <-time.After(300 * time.Millisecond):
	}

	close(release)
	if err := <-ticked; err != nil {
		t.Fatal(err)
	}
	if err := <-paused; err != nil {
		t.Fatal(err)
	}
	if got := r.state(t); got.dispatch != "SUBMITTED" {
		t.Fatalf("%+v", got)
	}
}

func TestDispatchRefusesUnsafeSettings(t *testing.T) {
	r := newDispatchRig(t)
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	valid := tradingrecord.NormalizationDispatchOptions{
		Grants: func(context.Context, artifactgrant.IssueCommand) (artifactgrant.Grant, error) {
			return artifactgrant.Grant{}, nil
		},
		ComputeOrigin: "https://compute.internal", Credential: func(context.Context) (string, error) { return "k", nil },
		RequestTimeout: time.Second, Lease: 10 * time.Second,
	}
	for name, change := range map[string]func(*tradingrecord.NormalizationDispatchOptions){
		"plain http":  func(o *tradingrecord.NormalizationDispatchOptions) { o.ComputeOrigin = "http://compute.internal" },
		"short lease": func(o *tradingrecord.NormalizationDispatchOptions) { o.Lease = time.Second },
		"no grants":   func(o *tradingrecord.NormalizationDispatchOptions) { o.Grants = nil },
		"no timeout":  func(o *tradingrecord.NormalizationDispatchOptions) { o.RequestTimeout = 0 },
	} {
		options := valid
		change(&options)
		if _, err := module.NewNormalizationDispatcher(r.runner, options); err == nil {
			t.Error("accepted", name)
		}
	}
}
