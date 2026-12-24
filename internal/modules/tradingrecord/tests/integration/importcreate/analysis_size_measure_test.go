package importcreate_test

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

// AIW-A28: how long preparation takes on a large V2 Revision, what the Worker process holds at its peak and what
// it writes. Nothing here asserts a timing. It is skipped unless it is asked for, with the settings of the result
// size measurement and:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_PREPARATION=1
//	TRADING_REVIEW_MEASURE_ROUNDS=3
func TestAnalysisPreparationSizeMeasurement(t *testing.T) {
	if os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_PREPARATION") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_PREPARATION=1 for the local preparation measurement")
	}
	rounds, err := strconv.Atoi(os.Getenv("TRADING_REVIEW_MEASURE_ROUNDS"))
	if err != nil || rounds < 1 {
		rounds = 1
	}
	// The Worker is the binary a deployment runs, so that its peak memory is that of this work alone.
	binary := filepath.Join(t.TempDir(), "worker")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "github.com/refinvest-dev/trading-review-api/cmd/worker")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatal("build the Worker:", err, string(output))
	}

	for _, shape := range sizedShapes(t) {
		payload := readSized(t, generateSized(t, shape), "v2")
		t.Run(shape.String(), func(t *testing.T) {
			published := newSizedRig(t, normalizationrun.ResultPinV2, payload, sizedResultLease, sizedRequestTimeout,
				storeProducerNames)
			if _, err := published.tick(t); err != nil {
				t.Fatal("publish:", err)
			}
			r := submissionRig{
				preparationRig: preparationOn(t, analysisOver(t, published.resultRig,
					published.revisionOf(t, published.session))),
				compute: &fakeAnalytics{jobs: map[string]map[string]any{}},
			}
			server := httptest.NewTLSServer(r.compute)
			t.Cleanup(server.Close)
			values := analysisWorkerValues(t, r.preparationRig, server.URL,
				writeFixture(t, "compute.pem", certificatePEM(server.Certificate().Raw)), "https://trading-review.test")
			// The defaults of the leases are the ones being measured.
			for _, name := range []string{"REQUEST_TIMEOUT", "PREPARE_LEASE", "SUBMIT_LEASE", "SWEEP_INTERVAL"} {
				delete(values, "TRADING_REVIEW_ANALYSIS_WORKER_"+name)
			}

			for round := range rounds {
				measurePreparation(t, r, binary, values, payload, round)
			}
		})
	}
}

// measurePreparation runs one Worker process over one admitted Run of the Revision.
func measurePreparation(t *testing.T, r submissionRig, binary string, values map[string]string, payload []byte,
	round int,
) {
	t.Helper()
	environment := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name := strings.ToUpper(entry)
		return strings.HasPrefix(name, "TRADING_REVIEW_") || strings.HasPrefix(name, "REFINVEST_")
	})
	for name, value := range values {
		environment = append(environment, name+"="+value)
	}
	worker, stop := startWorkerProcess(t, binary, environment)
	defer stop()
	idle := peakMemory(t, worker.Process.Pid)

	// Another analysis period gives another Run, which prepares the same Revision again.
	files := len(r.onDisk(t))
	runID := r.run(t, round)
	var claimed time.Time
	var took time.Duration
	for deadline := time.Now().Add(15 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		var phase string
		var leased bool
		if err := r.pool.QueryRow(r.ctx, `SELECT status,lease_nonce IS NOT NULL FROM trading_analysis_dispatches
WHERE run_id=$1`, runID).Scan(&phase, &leased); err != nil {
			t.Fatal(err)
		}
		if claimed.IsZero() && (leased || phase != "PENDING") {
			claimed = time.Now()
		}
		if phase != "PENDING" {
			took = time.Since(claimed)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("preparation did not end")
		}
	}
	peak := peakMemory(t, worker.Process.Pid)

	state := r.state(t, runID)
	var ledger, manifest, onDisk int64
	if err := r.pool.QueryRow(r.ctx, `SELECT
  COALESCE(max(byte_size) FILTER (WHERE role=$1),0),COALESCE(max(byte_size) FILTER (WHERE role=$2),0)
FROM trading_analysis_input_files`, ledgerFile, manifestFile).Scan(&ledger, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, content := range r.onDisk(t) {
		onDisk += int64(len(content))
	}
	stop()
	t.Logf("PREPARE round=%d payload=%d phase=%s failure=%q prepare=%v idlePeak=%d peak=%d ledger=%d manifest=%d "+
		"disk=%d newFiles=%d", round, len(payload), state.phase, state.failure, took.Round(time.Millisecond),
		idle, peak, ledger, manifest, onDisk, len(r.onDisk(t))-files)
}

// startWorkerProcess returns a Worker that listens. A local Windows machine fails some listens, so a Worker
// that ended before it did is started again.
func startWorkerProcess(t *testing.T, binary string, environment []string) (*exec.Cmd, func()) {
	t.Helper()
	for attempt := 1; ; attempt++ {
		log := &processOutput{}
		worker := exec.Command(binary)
		worker.Dir, worker.Env = t.TempDir(), environment
		worker.Stdout, worker.Stderr = log, log
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			_ = worker.Wait()
		}()
		stop := func() {
			_ = worker.Process.Kill()
			<-ended
		}

		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if strings.Contains(log.String(), `"msg":"listening"`) {
				return worker, stop
			}
			select {
			case <-ended:
			default:
				continue
			}
			break
		}
		stop()
		if attempt == 20 {
			t.Fatal("the Worker did not listen: ", log.String())
		}
		t.Log("start again:", log.String())
	}
}

// peakMemory is the largest resident size the process has had, in bytes.
func peakMemory(t *testing.T, pid int) int64 {
	t.Helper()
	var text string
	if runtime.GOOS == "windows" {
		output, err := exec.Command("powershell", "-NoProfile", "-Command",
			"(Get-Process -Id "+strconv.Itoa(pid)+").PeakWorkingSet64").Output()
		if err != nil {
			t.Fatal(err)
		}
		text = strings.TrimSpace(string(output))
	} else {
		status, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
		if err != nil {
			t.Fatal(err)
		}
		_, rest, found := strings.Cut(string(status), "VmHWM:")
		fields := strings.Fields(rest)
		if !found || len(fields) == 0 {
			t.Fatal("no peak resident size")
		}
		text = fields[0] + "000"
	}
	peak, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	return peak
}
