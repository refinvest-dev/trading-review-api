package importcreate_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// AIW-A26, AIW-A27, APG-A12, ARP-A11 and the deletion of completed Runs against the processes of a real Compute
// checkout over TLS with the CA of this fixture. Compute gets a schema of its own in the test database, built from
// the migrations of its checkout, so that no job of an earlier run is there. The test is skipped unless the
// Compute source and its interpreter are given.
const computePythonEnvironment = "TRADING_REVIEW_TEST_COMPUTE_PYTHON"

type computeProcess struct {
	cmd    *exec.Cmd
	output *processOutput
	done   chan struct{}
}

type processOutput struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (o *processOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.text.Write(p)
}

func (o *processOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.text.String()
}

// computeInstall is one Compute checkout with the environment its processes get.
type computeInstall struct {
	python, source string
	environment    []string
}

func (c computeInstall) start(t *testing.T, role string, arguments ...string) *computeProcess {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("testdata", "serve_compute.py"))
	if err != nil {
		t.Fatal(err)
	}
	p := &computeProcess{output: &processOutput{}, done: make(chan struct{})}
	p.cmd = exec.Command(c.python, append([]string{"-B", script, c.source, role}, arguments...)...)
	p.cmd.Env, p.cmd.Dir = c.environment, t.TempDir()
	p.cmd.Stdout, p.cmd.Stderr = p.output, p.output
	p.cmd.WaitDelay = 5 * time.Second
	if err := p.cmd.Start(); err != nil {
		t.Fatal("start Compute", role, err)
	}
	go func() {
		defer close(p.done)
		_ = p.cmd.Wait()
	}()
	t.Cleanup(func() {
		p.stop()
		if t.Failed() {
			t.Log("compute", role, p.output.String())
		}
	})

	return p
}

// stop kills the process this test started. The venv launcher takes its interpreter with it.
func (p *computeProcess) stop() {
	_ = p.cmd.Process.Kill()
	<-p.done
}

// computeEnvironment is this process's environment without any Compute setting of its own, then the given ones.
func computeEnvironment(values map[string]string) []string {
	environment := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name := strings.ToUpper(entry)
		return strings.HasPrefix(name, "REFINVEST_") || strings.HasPrefix(name, "PYTHON") ||
			strings.HasPrefix(name, "SSL_CERT")
	})
	for name, value := range values {
		environment = append(environment, name+"="+value)
	}

	return environment
}

const computeHost = "127.0.0.1"

func freePort(t *testing.T) int {
	t.Helper()
	// A local Windows machine fails some listens with WSAEFAULT, so this asks again.
	var err error
	for range 20 {
		var listener net.Listener
		if listener, err = net.Listen("tcp", net.JoinHostPort(computeHost, "0")); err == nil {
			defer listener.Close()
			return listener.Addr().(*net.TCPAddr).Port
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(err)

	return 0
}

type computeAPI struct {
	client *http.Client
	origin string
}

func (c computeAPI) get(t *testing.T, path string) (int, map[string]any) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, c.origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Internal-Api-Key", computeCredential)
	response, err := c.client.Do(request)
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&body)

	return response.StatusCode, body
}

// job reads the status of a job. A read that fails is asked again: the local Windows machine fails some socket
// calls, on Compute's database dials too.
func (c computeAPI) job(t *testing.T, id string) map[string]any {
	t.Helper()
	var status int
	var body map[string]any
	for range 10 {
		if status, body = c.get(t, "/trading-review/analytics-jobs/"+id); status == http.StatusOK {
			return body
		}
		t.Log("job status read", status)
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("job status", status, body)

	return nil
}

func within(t *testing.T, limit time.Duration, what string, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !ready(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for", what)
		}
	}
}

// computeSchema builds Compute's tables in a new schema and returns the connection URL that selects it.
func computeSchema(t *testing.T, r submissionRig, source string) string {
	t.Helper()
	migrations, err := filepath.Glob(filepath.Join(source, "..", "migrations", "*.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatal("no Compute migrations next to", source)
	}
	slices.Sort(migrations)
	schema := "compute_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	config := r.pool.Config().ConnConfig.Copy()
	config.RuntimeParams["search_path"] = schema
	connection, err := pgx.ConnectConfig(r.ctx, config)
	if err != nil {
		t.Fatal("Compute schema connection")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := connection.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error("drop Compute schema:", err)
		}
		_ = connection.Close(ctx)
	})
	if _, err := connection.Exec(r.ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	for _, path := range migrations {
		statements, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := connection.Exec(r.ctx, string(statements)); err != nil {
			t.Fatal("Compute migration", filepath.Base(path), err)
		}
	}

	dsn, err := url.Parse(r.pool.Config().ConnString())
	if err != nil {
		t.Fatal("fixture DB URL unavailable")
	}
	query := dsn.Query()
	query.Del("search_path")
	query.Set("options", "-c search_path="+schema)
	// libpq reads a plus sign as itself, not as a space.
	dsn.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")

	return dsn.String()
}

// grants counts the input grants of the Run and how many of them a download consumed.
func (s submissionRig) grantsOf(t *testing.T, runID int64) (issued, consumed, roles int) {
	t.Helper()
	if err := s.pool.QueryRow(s.ctx, `
SELECT count(*),count(consumed_at),count(DISTINCT role) FILTER (WHERE consumed_at IS NOT NULL)
FROM trading_analysis_input_grants WHERE run_id=$1`, runID).Scan(&issued, &consumed, &roles); err != nil {
		t.Fatal(err)
	}

	return issued, consumed, roles
}

func computeCheckout(t *testing.T) (source, python string) {
	t.Helper()
	source, python = os.Getenv(computeSourceEnvironment), os.Getenv(computePythonEnvironment)
	if source == "" || python == "" {
		t.Skip("set " + computeSourceEnvironment + " and " + computePythonEnvironment + " to run against a real Compute")
	}

	return source, python
}

// realCompute is the API process of a Compute checkout, the API Main that redeems the grants of the rig, and the
// settings of an analysis Worker between them.
type realCompute struct {
	computeInstall
	api          computeAPI
	certFile     string
	workerValues map[string]string
}

func (r submissionRig) startCompute(t *testing.T, source, python string) realCompute {
	t.Helper()
	// The API process of this repository redeems the input grants; the Worker issues them.
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	api := newImportMainFixture(t, r.harness, identity)
	for _, name := range []string{"importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
		delete(api.settings, name)
	}
	caller := api.settings["callers"].([]any)[0].(map[string]any)
	delete(caller, "createImportAllowed")
	api.settings["metadataEnabled"], caller["readAllowed"] = true, true
	api.settings["analysisInputGrantsEnabled"] = true
	api.settings["analysisInputGrantSettings"] = map[string]any{
		"root": r.root, "keyFile": r.keyFile, "keyVersion": "input-v1",
		"secretFile": writeFixture(t, "input.secret", sharedGrantSecret), "baseURL": "https://trading-review.test",
		"maxConcurrent": 2, "downloadTimeout": "30s",
	}
	apiBase, _, _, _ := startImportMain(t, api.lookup(t))

	// Both Compute processes and the Go processes trust the same self-signed certificate of 127.0.0.1.
	certificate := identity.tlsCertificate
	certFile := writeFixture(t, "fixture-ca.pem", certificatePEM(certificate.Certificate[0]))
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := writeFixture(t, "fixture.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	var versionSet struct {
		ImplementationDigest string `json:"implementationDigest"`
	}
	if err := json.Unmarshal(approvedVersionSet(t), &versionSet); err != nil {
		t.Fatal(err)
	}
	install := computeInstall{python: python, source: source, environment: computeEnvironment(map[string]string{
		"REFINVEST_DATABASE_URL":                            computeSchema(t, r, source),
		"REFINVEST_INTERNAL_API_KEY":                        computeCredential,
		"REFINVEST_TRADING_REVIEW_PAYLOAD_KEY":              base64.URLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)),
		"REFINVEST_TRADING_REVIEW_ACTIVE_JOB_LIMIT":         "8",
		"REFINVEST_TRADING_ANALYTICS_IMPLEMENTATION_DIGEST": versionSet.ImplementationDigest,
		"REFINVEST_TRADING_REVIEW_ARTIFACT_HOSTS":           strings.TrimPrefix(apiBase, "https://"),
		"SSL_CERT_FILE":                                     certFile,
	})}

	port := strconv.Itoa(freePort(t))
	compute := computeAPI{client: api.client, origin: "https://" + net.JoinHostPort(computeHost, port)}
	// A local Windows machine fails some listens, so an API that ended before it served is started again.
	computeProcess := install.start(t, "api", computeHost, port, certFile, keyFile)
	within(t, 120*time.Second, "the Compute API", func() bool {
		select {
		case <-computeProcess.done:
			t.Log("start the Compute API again")
			computeProcess = install.start(t, "api", computeHost, port, certFile, keyFile)
		default:
		}
		status, _ := compute.get(t, "/health")
		return status == http.StatusOK
	})

	return realCompute{computeInstall: install, api: compute, certFile: certFile,
		workerValues: analysisWorkerValues(t, r.preparationRig, compute.origin, certFile, apiBase)}
}

func TestAnalysisWorkerWithARealCompute(t *testing.T) {
	source, python := computeCheckout(t)

	r := submissionRig{preparationRig: preparationOn(t, newAnalysisDeletionRig(t))}
	r.installResultStorage(t)
	// The crashed attempt is taken again only after its 60-second lease, longer than a fixture context lasts.
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	r.ctx = ctx
	erase := scopeDeletions()["Book"].admit(t, r.analysisRig)

	real := r.startCompute(t, source, python)
	compute := real.api
	log := &capturedLog{listening: make(chan string, 1)}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(log.String())
		}
	})
	stopAnalysis, _ := startWorkerMain(t, real.workerValues, log)

	jobOf := func(runID int64) string {
		t.Helper()
		within(t, 60*time.Second, "a confirmed job", func() bool { return r.state(t, runID).phase == "SUBMITTED" })
		got := r.state(t, runID)
		if got.run != "RUNNING" || got.job == "" {
			t.Fatalf("submitted = %+v", got)
		}

		return got.job
	}

	// AIW-A26: admission, preparation, create, one download of each file, PENDING and then the worker's turn.
	first := r.tradedRun(t, 0)
	firstJob := jobOf(first)
	if got := compute.job(t, firstJob); got["status"] != "PENDING" || got["coreAnalysisRunId"] != strconv.FormatInt(first, 10) {
		t.Fatal("before a worker", got)
	}
	if issued, consumed, _ := r.grantsOf(t, first); issued != 2 || consumed != 0 {
		t.Fatal("grants before a worker", issued, consumed)
	}
	mustTellAMissingJob(t, compute, firstJob)
	worker := real.start(t, "worker")
	// ARP-A11: from there the Go Worker follows the job, publishes its result and acknowledges it.
	r.mustPublish(t, compute, first, firstJob, 1)
	reads := r.serve(t)
	reads.mustShowResult(t, first)
	reads.mustShowUnits(t, first)
	reads.mustShowEvidence(t, first, "AVAILABLE")
	worker.stop()

	// AIW-A27: the worker dies after it consumed both grants; a new worker takes the job after its lease.
	second := r.tradedRun(t, 1)
	secondJob := jobOf(second)
	dying := real.start(t, "worker-dies-after-download")
	select {
	case <-dying.done:
	case <-time.After(90 * time.Second):
		t.Fatal("the worker did not die", compute.job(t, secondJob))
	}
	if code := dying.cmd.ProcessState.ExitCode(); code != 3 {
		t.Fatal("exit", code, dying.output.String())
	}
	died := time.Now()
	left := compute.job(t, secondJob)
	_, consumed, _ := r.grantsOf(t, second)
	t.Logf("A27 after the crash job=%v attempt=%v consumed=%d", left["status"], left["attempt"], consumed)
	if left["status"] != "RUNNING" || consumed != 2 {
		t.Fatal("after the crash", left)
	}
	// APG-A12: the same attempt is taken again after its lease and cannot read its inputs any more. The Go Worker
	// starts the next one with new grants.
	worker = real.start(t, "worker")
	r.mustPublish(t, compute, second, secondJob, 2)
	t.Logf("A27 published %s after the crash", time.Since(died).Round(time.Second))

	// The deletion Worker removes the completed Runs and their results: Compute answers ABSENT for each and forgets
	// the job.
	runs, err := erase()
	if err != nil || runs != 2 {
		t.Fatal("admit deletion", runs, err)
	}
	stopDeletion, _ := startWorkerMain(t, deletionWorkerValues(t, r.preparationRig, compute.origin, real.certFile))
	within(t, 90*time.Second, "the Book deletion", func() bool {
		var state string
		err := r.pool.QueryRow(r.ctx, `SELECT state FROM trading_deletion_requests WHERE id=$1`, deleteRequestID).
			Scan(&state)
		return err == nil && state == "COMPLETED"
	})
	for _, job := range []string{firstJob, secondJob} {
		status, body := compute.get(t, "/trading-review/analytics-jobs/"+job)
		t.Logf("after deletion job status=%d code=%v", status, body["code"])
		if status == http.StatusOK {
			t.Fatal("the job is still there", body)
		}
	}
	if files := r.onDisk(t); len(files) != 0 {
		t.Fatal("input files left", len(files))
	}
	for _, table := range []string{"trading_analysis_runs", "trading_analysis_results",
		"trading_analysis_result_chunks", "trading_analysis_result_acks"} {
		if n := r.count(t, `SELECT count(*) FROM `+table); n != 0 {
			t.Error("left in", table, n)
		}
	}
	stopDeletion()
	stopAnalysis()
	worker.stop()
}

// absentJob has the form of a job ID.
const absentJob = "01890000-0000-7000-8000-000000000000"

// mustTellAMissingJob checks what the clients rely on to tell a missing job from a route that Compute does not have.
func mustTellAMissingJob(t *testing.T, compute computeAPI, jobID string) {
	t.Helper()
	for path, want := range map[string]int{
		"/trading-review/analytics-jobs/" + absentJob:                   http.StatusNotFound,
		"/trading-review/analytics-jobs/" + absentJob + "/cancellation": http.StatusMethodNotAllowed,
		"/trading-review/jobs/" + absentJob + "/acknowledgement":        http.StatusMethodNotAllowed,
		"/trading-review/no-such-jobs/" + absentJob:                     http.StatusNotFound,
		"/trading-review/no-such-jobs/" + absentJob + "/cancellation":   http.StatusNotFound,
	} {
		status, body := compute.get(t, path)
		if status != want || (want == http.StatusNotFound) != (body["code"] == "JOB_NOT_FOUND") {
			t.Errorf("%s = %d %v", path, status, body)
		}
	}
	if got := compute.job(t, jobID); got["status"] != "PENDING" {
		t.Error("asking for the route changed the job", got["status"])
	}
}

// tradedRun admits a Run whose analysis period, unlike that of run, has the trades of the Revision in it.
func (s submissionRig) tradedRun(t *testing.T, index int) int64 {
	t.Helper()
	day := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, index)

	return s.admitted(t, fmt.Sprintf("traded-%d", index), day.Format(time.DateOnly)).ID
}

// mustPublish waits until the Worker has published and acknowledged the result of a job, and checks that Compute
// dropped its copy of the payload.
func (s submissionRig) mustPublish(t *testing.T, compute computeAPI, runID int64, jobID string, attempt int) {
	t.Helper()
	acknowledged := `SELECT count(*) FROM trading_analysis_result_acks WHERE status='ACKED' AND run_id=` +
		strconv.FormatInt(runID, 10)
	within(t, 150*time.Second, "the acknowledgement of "+jobID, func() bool { return s.count(t, acknowledged) == 1 })

	var status, state, payloadID, failure string
	var bytes, metrics, memberships, units int64
	if err := s.pool.QueryRow(s.ctx, `
SELECT r.status,COALESCE(r.failure_code,''),x.status,x.payload_id,x.byte_size,
  (SELECT count(*) FROM trading_analysis_result_metrics m WHERE m.run_id=r.id),
  (SELECT count(*) FROM trading_analysis_result_memberships m WHERE m.run_id=r.id),
  (SELECT count(*) FROM trading_analysis_result_units u WHERE u.run_id=r.id)
FROM trading_analysis_runs r JOIN trading_analysis_results x ON x.run_id=r.id WHERE r.id=$1`, runID).
		Scan(&status, &failure, &state, &payloadID, &bytes, &metrics, &memberships, &units); err != nil {
		t.Fatal(err)
	}
	job := compute.job(t, jobID)
	issued, consumed, roles := s.grantsOf(t, runID)
	gone, body := compute.get(t, "/trading-review/terminal-payloads/"+payloadID)
	t.Logf("A11 run=%s job=%v attempt=%v grants issued=%d consumed=%d payload bytes=%d metrics=%d "+
		"memberships=%d units=%d after ACK=%d %v",
		status, job["status"], job["attempt"], issued, consumed, bytes, metrics, memberships, units, gone, body["code"])
	if status != "COMPLETED" || failure != "" || state != "PUBLISHED" || metrics == 0 || memberships == 0 ||
		units == 0 || job["status"] != "COMPLETED" ||
		job["attempt"] != float64(attempt) || issued != 2*attempt || consumed != 2*attempt || roles != 2 {
		t.Fatal("not published as expected", status, failure, state, job)
	}
	if gone != http.StatusNotFound {
		t.Fatal("Compute still delivers the payload", gone)
	}
}

// deletionWorkerValues are the settings of a Book deletion Worker that shares the input root and workspace of
// the analysis Worker and has no other copy to remove.
func deletionWorkerValues(t *testing.T, r preparationRig, origin, caFile string) map[string]string {
	t.Helper()
	const prefix = "TRADING_REVIEW_BOOK_DELETE_"
	const storageID = "00000000-0000-4000-8000-000000000010"
	core, native := t.TempDir(), t.TempDir()
	for _, name := range []string{
		filepath.Join(core, "objects"), filepath.Join(core, "staging"), filepath.Join(core, "workspaces", "control"),
		filepath.Join(core, "workspaces", "data"), filepath.Join(native, "objects"),
		filepath.Join(native, "go-upload-staging"), filepath.Join(native, "go-upload-discard"),
		filepath.Join(native, "go-upload-locks"),
	} {
		if err := os.MkdirAll(name, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(native, "go-upload-storage-id"), []byte(storageID), 0o600); err != nil {
		t.Fatal(err)
	}

	return map[string]string{
		"TRADING_REVIEW_DATABASE_URL": workerDSN(t, r.pool), "TRADING_REVIEW_STARTUP_TIMEOUT": "8s",
		"TRADING_REVIEW_WORKER_MODE": "book-deletion", "TRADING_REVIEW_WORKER_ADDR": "127.0.0.1:0",
		prefix + "CORE_RAW_ROOT": core, prefix + "GO_RAW_ROOT": native, prefix + "STORAGE_ID": storageID,
		prefix + "CORE_WORKSPACE_ROOT": r.workspace, prefix + "REVISION_ROOT": t.TempDir(),
		prefix + "ANALYSIS_INPUT_ROOT": r.root, prefix + "CORE_TEMP_ROOTS": t.TempDir(),
		prefix + "COMPUTE_ORIGIN": origin, prefix + "COMPUTE_CA_FILE": caFile, prefix + "POLL_INTERVAL": "50ms",
		"REFINVEST_INTERNAL_API_KEY": computeCredential,
	}
}
