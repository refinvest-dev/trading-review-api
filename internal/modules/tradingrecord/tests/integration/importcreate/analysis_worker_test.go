package importcreate_test

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

// D9 unit U5: the analysis mode of the Worker Main. The acceptance criteria are AIW-A25 to AIW-A28 of the
// design; this file has A25, against a Compute of this test.

// workerDSN is the database of the fixture, with its schema, as a connection string for a Main.
func workerDSN(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	database := pool.Config()
	dsn, err := url.Parse(database.ConnString())
	if err != nil {
		t.Fatal("fixture DB URL unavailable")
	}
	query := dsn.Query()
	query.Set("search_path", database.ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = query.Encode()

	return dsn.String()
}

func writeFixture(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func certificatePEM(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// analysisWorkerValues are the settings of an analysis Worker over the files of the rig.
func analysisWorkerValues(t *testing.T, r preparationRig, origin, caFile, grantBase string) map[string]string {
	t.Helper()
	const prefix = "TRADING_REVIEW_ANALYSIS_WORKER_"

	return map[string]string{
		"TRADING_REVIEW_DATABASE_URL": workerDSN(t, r.pool), "TRADING_REVIEW_STARTUP_TIMEOUT": "8s",
		"TRADING_REVIEW_WORKER_MODE": "analysis", "TRADING_REVIEW_WORKER_ADDR": "127.0.0.1:0",
		prefix + "INPUT_ROOT": r.root, prefix + "WORKSPACE_ROOT": r.workspace,
		prefix + "KEY_FILE": r.keyFile, prefix + "KEY_VERSION": "input-v1",
		prefix + "GRANT_SECRET_FILE": writeFixture(t, "input.secret", sharedGrantSecret),
		prefix + "GRANT_BASE_URL":    grantBase,
		prefix + "COMPUTE_ORIGIN":    origin,
		prefix + "COMPUTE_CA_FILE":   caFile,
		prefix + "REQUEST_TIMEOUT":   "5s", prefix + "PREPARE_LEASE": "1m", prefix + "SUBMIT_LEASE": "20s",
		prefix + "POLL_LEASE": "20s", prefix + "POLL_INTERVAL": "50ms",
		prefix + "RESULT_LEASE": "1m", prefix + "TRANSFER_TIMEOUT": "20s",
		prefix + "SNOWFLAKE_NODE": strconv.Itoa(resultNode),
		prefix + "INTERVAL":       "20ms", prefix + "SWEEP_INTERVAL": "100ms",
		"REFINVEST_INTERNAL_API_KEY": computeCredential,
	}
}

func healthStatus(address string) int {
	response, err := http.Get("http://" + address + "/readyz")
	if err != nil {
		return 0
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)

	return response.StatusCode
}

// AIW-A25: the Worker Main prepares and submits, sweeps what a crashed writer left, raises the operator
// alerts, finishes the running step on a stop and claims nothing after it.
func TestAnalysisWorkerMainTakesARunToRunning(t *testing.T) {
	r := submissionRig{
		preparationRig: newPreparationRig(t),
		compute:        &fakeAnalytics{jobs: map[string]map[string]any{}},
	}
	r.installResultStorage(t)
	server := httptest.NewTLSServer(r.compute)
	t.Cleanup(server.Close)
	caFile := writeFixture(t, "compute.pem", certificatePEM(server.Certificate().Raw))

	first := r.run(t, 0)
	leftover := filepath.Join(r.root, r.revision, ".building-1.tmp")
	if err := os.Mkdir(filepath.Dir(leftover), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leftover, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	values := analysisWorkerValues(t, r.preparationRig, server.URL, caFile, "https://trading-review.test")
	log := &capturedLog{listening: make(chan string, 1)}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(log.String())
		}
	})
	stop, address := startWorkerMain(t, values, log)
	phase := func(runID int64, want string) func() bool {
		return func() bool { return r.state(t, runID).phase == want }
	}
	logged := func(text string) func() bool {
		return func() bool { return strings.Contains(log.String(), text) }
	}

	waitFor(t, "the first job", phase(first, "SUBMITTED"))
	if got := r.state(t, first); got.run != "RUNNING" || r.compute.jobCount() != 1 {
		t.Fatalf("first = %+v", got)
	}
	waitFor(t, "the sweep", func() bool {
		_, err := os.Stat(leftover)
		return os.IsNotExist(err)
	})
	waitFor(t, "readiness", func() bool { return healthStatus(address) == http.StatusOK })

	// A refused credential is an alert and the Run waits; a later send goes through.
	r.compute.answerWith(refuse(401, "UNAUTHORIZED"))
	refused := r.run(t, 1)
	waitFor(t, "the access alert", logged(`"code":"compute_access_refused"`))
	if got := r.state(t, refused); got.run != "PENDING" || got.failure != "" {
		t.Fatalf("refused = %+v", got)
	}
	r.compute.answerWith(nil)
	r.due(t, refused)
	waitFor(t, "the resend", phase(refused, "SUBMITTED"))

	// An unknown create that has used its resends is held: one alert at once, and the count from then on.
	r.compute.answerWith(disconnect)
	held := r.run(t, 2)
	waitFor(t, "an unknown create", phase(held, "CREATE_UNKNOWN"))
	r.exec(t, `UPDATE trading_analysis_dispatches SET unknown_resends=8,next_attempt_at=clock_timestamp()
WHERE run_id=$1`, held)
	waitFor(t, "the held Run", phase(held, "CREATE_HELD"))
	waitFor(t, "the held alert", logged(`"code":"create_held","runs":1`))

	// The send that runs at the stop finishes; the Run that is ready next to it is not claimed.
	sending, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.compute.answerWith(func(http.ResponseWriter, analyticsCall) bool {
		once.Do(func() {
			close(sending)
			<-release
		})
		return false
	})
	running := r.run(t, 3)
	select {
	case <-sending:
	case <-time.After(20 * time.Second):
		t.Fatal("no create was sent")
	}
	waiting := r.run(t, 4)
	waitFor(t, "preparation beside a slow send", phase(waiting, "SUBMIT_READY"))
	calls := len(r.compute.sent())
	time.AfterFunc(500*time.Millisecond, func() { close(release) })
	stop()

	if got := r.state(t, running); got.phase != "SUBMITTED" || got.run != "RUNNING" || got.leased {
		t.Fatalf("drained = %+v", got)
	}
	if got := r.state(t, waiting); got.phase != "SUBMIT_READY" || got.leased || got.fenced ||
		len(r.compute.sent()) != calls {
		t.Fatalf("claimed after the stop = %+v", got)
	}

	written := log.String()
	// Every temporary path of this test starts with this folder. The name of one folder under it, such as
	// 005, is also found in a log time or a port.
	temporary := filepath.Base(filepath.Dir(r.root))
	for _, secret := range []string{
		computeCredential, "internal/analysis-input-grants", "password", "postgres://",
		temporary, "input.secret", "input.key", "BEGIN CERTIFICATE",
	} {
		if strings.Contains(written, secret) {
			t.Error("logged", secret)
		}
	}
	for _, event := range []string{`"msg":"draining"`, `"msg":"stopped"`} {
		if !strings.Contains(written, event) {
			t.Error("missing", event)
		}
	}
}

// AIW-A25: what the mode needs and cannot open stops the start, and names no path.
func TestAnalysisWorkerMainRefusesToStartWithoutItsFiles(t *testing.T) {
	r := newPreparationRig(t)
	missing := filepath.Join(t.TempDir(), "absent")
	for _, name := range []string{"INPUT_ROOT", "WORKSPACE_ROOT", "KEY_FILE", "GRANT_SECRET_FILE", "COMPUTE_CA_FILE"} {
		values := analysisWorkerValues(t, r, "https://compute.test", "", "https://trading-review.test")
		values["TRADING_REVIEW_ANALYSIS_WORKER_"+name] = missing
		log := &capturedLog{listening: make(chan string, 1)}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		code := bootstrap.Main(ctx, config.Worker, func(key string) (string, bool) {
			value, present := values[key]
			return value, present
		}, log)
		cancel()
		if code != 1 || strings.Contains(log.String(), "absent") || strings.Contains(log.String(), `"listening"`) {
			t.Error(name, code, log.String())
		}
	}
}
