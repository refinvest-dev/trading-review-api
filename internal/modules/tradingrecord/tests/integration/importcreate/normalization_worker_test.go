package importcreate_test

import (
	"bytes"
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

// TestNormalizationWorkerMainPublishesAnAdmittedRun runs the API and Worker processes against one database: the
// Worker submits, Compute downloads the raw files from the API, and the Worker publishes and acknowledges.
func TestNormalizationWorkerMainPublishesAnAdmittedRun(t *testing.T) {
	r := newDispatchRig(t)
	if _, err := r.pool.Exec(r.ctx, pollSchema+resultSchema+publicationSchema); err != nil {
		t.Fatal("prepare isolated Worker schema:", err)
	}

	secrets := t.TempDir()
	keyFile, secretFile := filepath.Join(secrets, "wrapping-key"), filepath.Join(secrets, "grant-secret")
	// testWrapping seals the DEK with this key.
	for path, fill := range map[string]byte{keyFile: 5, secretFile: 6} {
		if err := os.WriteFile(path, bytes.Repeat([]byte{fill}, 32), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	storageID, err := os.ReadFile(filepath.Join(r.root, "go-upload-storage-id"))
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	for _, name := range []string{"control", "data"} {
		if err := os.Mkdir(filepath.Join(workspace, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	api := newImportMainFixture(t, r.harness, identity)
	for _, name := range []string{"importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
		delete(api.settings, name)
	}
	caller := api.settings["callers"].([]any)[0].(map[string]any)
	delete(caller, "createImportAllowed")
	// The redemption route is added to a delegated API; it does not start one on its own.
	api.settings["metadataEnabled"], caller["readAllowed"] = true, true
	api.settings["normalizationArtifactGrantsEnabled"] = true
	api.settings["normalizationArtifactGrantSettings"] = map[string]any{
		"root": r.root, "storageId": strings.TrimSpace(string(storageID)), "keyFile": keyFile, "keyVersion": "k1",
		"secretFile": secretFile, "baseURL": "https://trading-review.test", "maxConcurrent": 2, "downloadTimeout": "5s",
	}
	apiBase, _, _, _ := startImportMain(t, api.lookup(t))

	// The job of the admitted dispatch is known before the Worker starts, so no field of it changes afterwards.
	var computeKey, attemptToken string
	if err := r.pool.QueryRow(r.ctx, `SELECT d.compute_key,r.attempt_token::text FROM trading_normalization_dispatches d
JOIN trading_normalization_runs r ON r.id=d.run_id`).Scan(&computeKey, &attemptToken); err != nil {
		t.Fatal(err)
	}
	jobID := "job-" + computeKey[:8]
	var completed atomic.Bool
	jobs := &fakeJobs{compute: r.compute, jobs: map[string]*fakeJob{jobID: {
		status: "RUNNING", action: "NONE", token: attemptToken,
		change: func(status map[string]any) {
			if completed.Load() {
				status["status"] = "COMPLETED"
				delete(status, "grantAction")
				delete(status, "grantRefreshDeadlineAt")
			}
		},
	}}}
	results := &fakeResults{jobs: jobs}
	r.compute.jobs = results

	certificate := filepath.Join(secrets, "compute.pem")
	encoded := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.server.Certificate().Raw})
	if err := os.WriteFile(certificate, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	database := r.pool.Config()
	dsn, err := url.Parse(database.ConnString())
	if err != nil {
		t.Fatal("fixture DB URL unavailable")
	}
	query := dsn.Query()
	query.Set("search_path", database.ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = query.Encode()
	stop, address := startWorkerMain(t, map[string]string{
		"TRADING_REVIEW_DATABASE_URL": dsn.String(), "TRADING_REVIEW_STARTUP_TIMEOUT": "8s",
		"TRADING_REVIEW_WORKER_MODE": "normalization", "TRADING_REVIEW_WORKER_ADDR": "127.0.0.1:0",
		"TRADING_REVIEW_NORMALIZATION_WORKSPACE_ROOT":    workspace,
		"TRADING_REVIEW_NORMALIZATION_RAW_ROOT":          r.root,
		"TRADING_REVIEW_NORMALIZATION_STORAGE_ID":        strings.TrimSpace(string(storageID)),
		"TRADING_REVIEW_NORMALIZATION_KEY_FILE":          keyFile,
		"TRADING_REVIEW_NORMALIZATION_KEY_VERSION":       "k1",
		"TRADING_REVIEW_NORMALIZATION_GRANT_SECRET_FILE": secretFile,
		"TRADING_REVIEW_NORMALIZATION_GRANT_BASE_URL":    apiBase,
		"TRADING_REVIEW_NORMALIZATION_COMPUTE_ORIGIN":    r.server.URL,
		"TRADING_REVIEW_NORMALIZATION_COMPUTE_CA_FILE":   certificate,
		"TRADING_REVIEW_NORMALIZATION_REQUEST_TIMEOUT":   "3s",
		"TRADING_REVIEW_NORMALIZATION_LEASE":             "15s",
		"TRADING_REVIEW_NORMALIZATION_RESULT_LEASE":      "3m",
		"TRADING_REVIEW_NORMALIZATION_INTERVAL":          "20ms",
		"TRADING_REVIEW_NORMALIZATION_POLL_INTERVAL":     "20ms",
		"REFINVEST_INTERNAL_API_KEY":                     "test-internal-key",
	})

	waitFor(t, "the create request", func() bool { return len(r.compute.requests()) == 1 })
	create := r.compute.requests()[0]

	// Compute's part: fetch every granted file from the API process, then finish the job.
	grants := create.body["artifactAccessGrants"].([]any)
	if len(grants) != 2 {
		t.Fatal(grants)
	}
	for _, item := range grants {
		uri := item.(map[string]any)["accessUri"].(string)
		if !strings.HasPrefix(uri, apiBase+"/") {
			t.Fatal("grant of another origin")
		}
		for attempt, want := range []int{http.StatusOK, http.StatusNotFound} {
			response, err := api.client.Get(uri)
			if err != nil {
				t.Fatal("redeem failed")
			}
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode != want || (attempt == 0 && !bytes.Equal(body, r.payload)) {
				t.Fatal("redemption", attempt, response.StatusCode, err)
			}
		}
	}
	document := resultFor(t, create, jobID, attemptToken)
	payload := encode(t, document)
	results.mu.Lock()
	results.document, results.payload = document, payload
	results.mu.Unlock()
	completed.Store(true)

	waitFor(t, "publication and acknowledgement", func() bool {
		var done bool
		err := r.pool.QueryRow(r.ctx, `SELECT
  (SELECT status='PUBLISHED' FROM trading_normalization_runs)
  AND EXISTS (SELECT 1 FROM trading_normalization_ack_dispatches WHERE status='ACKNOWLEDGED')`).Scan(&done)
		return err == nil && done
	})
	var session string
	var revisions int
	if err := r.pool.QueryRow(r.ctx, `SELECT s.status,(SELECT count(*) FROM trading_ledger_revisions)
FROM trading_import_sessions s WHERE s.id=$1`, r.session).Scan(&session, &revisions); err != nil ||
		session != "ACCEPTED" || revisions != 1 {
		t.Fatal(session, revisions, err)
	}
	waitFor(t, "readiness", func() bool {
		response, err := http.Get("http://" + address + "/readyz")
		if err != nil {
			return false
		}
		defer response.Body.Close()
		return response.StatusCode == http.StatusOK
	})
	stop()
	results.mu.Lock()
	defer results.mu.Unlock()
	if len(results.acks) != 1 || results.acks[0].body["disposition"] != "PERSISTED" {
		t.Fatal(results.acks)
	}
}

// startWorkerMain runs the Worker Main and returns its stop function and health address. The sinks receive what
// it logs.
func startWorkerMain(t *testing.T, values map[string]string, sinks ...io.Writer) (func(), string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
	done := make(chan int, 1)
	go func() {
		done <- bootstrap.Main(ctx, config.Worker, func(key string) (string, bool) {
			value, present := values[key]
			return value, present
		}, io.MultiWriter(append(sinks, log)...))
		close(done)
	}()

	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Error("Worker Main returned nonzero", code)
			}
		case <-time.After(20 * time.Second):
			t.Error("Worker Main did not exit")
		}
	}
	t.Cleanup(stop)

	select {
	case address := <-log.listening:
		return stop, address
	case code := <-done:
		stopped = true
		t.Fatal("Worker Main exited before listening", code)
	case <-time.After(10 * time.Second):
		t.Fatal("Worker Main did not listen")
	}
	return stop, ""
}

func waitFor(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ready(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for", what)
		}
	}
}

func TestCleanupKeepsWhatALaterStepReads(t *testing.T) {
	r := newResultRig(t)
	cleanup, closeCleanup, err := normalization.NewCleaner(r.pool, r.workspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeCleanup)
	clean := func() {
		t.Helper()
		if more, err := cleanup(r.ctx); err != nil || more {
			t.Fatal("cleanup:", more, err)
		}
	}
	const stages = `SELECT count(*) FROM trading_normalization_result_staging`
	const rows = `SELECT count(*) FROM trading_normalization_ack_dispatches`

	// A verified stage waits for publication, also after its Session is being deleted.
	r.pause(t, true)
	r.mustReceive(t, true)
	r.exec(t, `UPDATE trading_import_sessions SET deletion_pending=true`)
	clean()
	if r.count(t, stages) != 1 {
		t.Fatal("removed a stage the receiver still reads")
	}
	// A finished Run has no reader of its stage.
	r.exec(t, `UPDATE trading_import_sessions SET deletion_pending=false`)
	r.exec(t, `UPDATE trading_normalization_runs SET status='OBSOLETE'`)
	clean()
	if r.count(t, stages) != 0 {
		t.Fatal("kept the stage of a finished Run")
	}

	r.exec(t, `
INSERT INTO trading_normalization_ack_dispatches (id,run_id,core_import_session_id,compute_job_id,payload_id,
  payload_sha256,result_hash,attempt_token,deletion_generation,disposition,idempotency_key,retry_policy_json,
  payload_expires_at,status,next_attempt_at,created_at,updated_at)
SELECT gen_random_uuid(),r.id,v.session,'job','payload-'||v.n,repeat('a',64),repeat('b',64),r.attempt_token,0,
  'PERSISTED',repeat(v.n,64),'{}',now(),v.status,now(),now(),now()
FROM trading_normalization_runs r,
  (VALUES ('1',$1::bigint,'ACKNOWLEDGED'),('2',999::bigint,'PENDING'),('3',999::bigint,'TERMINAL_FAILURE'),
    ('4',999::bigint,'ACKNOWLEDGED')) v(n,session,status)`, r.session)
	clean()
	var kept string
	if err := r.pool.QueryRow(r.ctx, `SELECT string_agg(payload_id,',' ORDER BY payload_id)
FROM trading_normalization_ack_dispatches`).Scan(&kept); err != nil || kept != "payload-1,payload-2" {
		t.Fatal("kept:", kept, err, r.count(t, rows))
	}
}
