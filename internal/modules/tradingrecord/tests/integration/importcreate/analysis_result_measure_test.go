package importcreate_test

import (
	"context"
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

// ARP-A12: what a large result of a real Compute costs from its receipt to its acknowledgement and at its deletion.
// Nothing here asserts a timing. It is skipped unless it is asked for, with the settings of the result size
// measurement, those of the run against a real Compute and:
//
//	TRADING_REVIEW_MEASURE_ANALYSIS_RESULT=1
//	TRADING_REVIEW_MEASURE_ROUNDS=3
func TestAnalysisResultSizeMeasurement(t *testing.T) {
	if os.Getenv("TRADING_REVIEW_MEASURE_ANALYSIS_RESULT") != "1" {
		t.Skip("set TRADING_REVIEW_MEASURE_ANALYSIS_RESULT=1 for the local result measurement")
	}
	source, python := computeCheckout(t)
	rounds := measuredRounds()
	binary := buildWorker(t)

	for _, shape := range sizedShapes(t) {
		payload := readSized(t, generateSized(t, shape), "v2")
		t.Run(shape.String(), func(t *testing.T) {
			published := newSizedRig(t, normalizationrun.ResultPinV2, payload, sizedResultLease, sizedRequestTimeout,
				storeProducerNames)
			if _, err := published.tick(t); err != nil {
				t.Fatal("publish the Revision:", err)
			}
			revision := published.revisionOf(t, published.session)
			published.installDeletion(t)
			r := submissionRig{preparationRig: preparationOn(t, openAnalysis(t, published.resultRig, revision))}
			r.installResultStorage(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
			defer cancel()
			r.ctx = ctx
			erase := scopeDeletions()["Book"].admit(t, r.analysisRig)

			real := r.startCompute(t, source, python)
			real.start(t, "worker")
			values := defaultWorkerTimes(real.workerValues)
			for round := range rounds {
				r.measureResult(t, real, binary, values, round)
			}
			reads := r.serve(t)
			runID := r.number(t, `SELECT max(id) FROM trading_analysis_runs`)
			reads.mustShowResult(t, runID)
			reads.mustShowUnits(t, runID)
			reads.mustShowEvidence(t, runID, "AVAILABLE")
			t.Log("pairs read", reads.mustListEveryPair(t, runID))
			reads.measureReads(t, runID, append(resultReads(), unitList("?size=100"),
				unitList("?size=100&membershipRole=SUBJECT"), oneUnit(reads.unitsOf(t, runID)[0]),
				evidenceOf(reads.unitsOf(t, runID)[0], "?size=100"))...)
			r.measureResultDeletion(t, real, erase)
		})
	}
}

func measuredRounds() int {
	rounds, err := strconv.Atoi(os.Getenv("TRADING_REVIEW_MEASURE_ROUNDS"))
	if err != nil || rounds < 1 {
		return 1
	}

	return rounds
}

// buildWorker builds the binary a deployment runs, so that its peak memory is that of the measured work alone.
func buildWorker(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "worker")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "github.com/refinvest-dev/trading-review-api/cmd/worker")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatal("build the Worker:", err, string(output))
	}

	return binary
}

// defaultWorkerTimes drops the short times of the tests: the defaults are the ones being measured.
func defaultWorkerTimes(values map[string]string) map[string]string {
	for _, name := range []string{"REQUEST_TIMEOUT", "PREPARE_LEASE", "SUBMIT_LEASE", "SWEEP_INTERVAL", "POLL_LEASE",
		"RESULT_LEASE", "TRANSFER_TIMEOUT"} {
		delete(values, "TRADING_REVIEW_ANALYSIS_WORKER_"+name)
	}

	return values
}

func workerProcessEnvironment(values map[string]string) []string {
	environment := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name := strings.ToUpper(entry)
		return strings.HasPrefix(name, "TRADING_REVIEW_") || strings.HasPrefix(name, "REFINVEST_")
	})
	for name, value := range values {
		environment = append(environment, name+"="+value)
	}

	return environment
}

const resultRelations = `(VALUES ('trading_analysis_results'),('trading_analysis_result_chunks'),
  ('trading_analysis_result_metrics'),('trading_analysis_result_memberships'),('trading_analysis_result_units'),
  ('trading_analysis_result_pairs'))`

func (r submissionRig) number(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := r.pool.QueryRow(r.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

// measureResult has one Worker process prepare and submit a Run, waits for Compute, and then gives the completed job
// to a new process, whose peak is therefore that of the result alone.
func (r submissionRig) measureResult(t *testing.T, real realCompute, binary string, values map[string]string,
	round int,
) {
	t.Helper()
	environment := workerProcessEnvironment(values)
	runID := r.tradedRun(t, round)
	_, stop := startWorkerProcess(t, binary, environment)
	within(t, 10*time.Minute, "a confirmed job", func() bool { return r.state(t, runID).job != "" })
	stop()
	jobID := r.state(t, runID).job
	started := time.Now()
	var job map[string]any
	within(t, 20*time.Minute, "the end of the job", func() bool {
		job = real.api.job(t, jobID)
		return job["status"] == "COMPLETED" || job["status"] == "FAILED"
	})
	calculated := time.Since(started)
	if job["status"] != "COMPLETED" {
		t.Fatal("Compute did not complete the job", job["failure"])
	}

	// The killed process may have left a poll claimed.
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp(),
lease_until=CASE WHEN lease_nonce IS NOT NULL THEN clock_timestamp() END WHERE run_id=`+strconv.FormatInt(runID, 10))
	const size = `SELECT COALESCE(sum(pg_total_relation_size(name::regclass)),0)::bigint FROM ` + resultRelations +
		` relations(name)`
	const wal = `SELECT (pg_current_wal_insert_lsn()-'0/0')::bigint`
	sizeBefore, walBefore := r.number(t, size), r.number(t, wal)
	worker, stop := startWorkerProcess(t, binary, environment)
	defer stop()
	idle := peakMemory(t, worker.Process.Pid)

	// Each stage is dated when it is first seen, 5 ms apart.
	const stage = `SELECT CASE
  WHEN EXISTS (SELECT 1 FROM trading_analysis_result_acks a WHERE a.run_id=d.run_id AND a.status='ACKED') THEN 4
  WHEN x.status='PUBLISHED' THEN 3 WHEN x.status='SEALED' THEN 2 WHEN d.status='RESULT_READY' THEN 1 ELSE 0 END
FROM trading_analysis_dispatches d LEFT JOIN trading_analysis_results x USING (run_id) WHERE d.run_id=$1`
	var reached [5]time.Time
	var walAt [5]int64
	for deadline, seen := time.Now().Add(20*time.Minute), int64(0); seen < 4; time.Sleep(5 * time.Millisecond) {
		if now := r.number(t, stage, runID); now > seen {
			position := r.number(t, wal)
			for step := seen + 1; step <= now; step++ {
				reached[step], walAt[step] = time.Now(), position
			}
			seen = now
		}
		if got := r.state(t, runID); got.run == "FAILED" || time.Now().After(deadline) {
			t.Fatalf("the result was not acknowledged: %+v", got)
		}
	}
	peak := peakMemory(t, worker.Process.Pid)

	var bytes, metrics, memberships, units int64
	if err := r.pool.QueryRow(r.ctx, `SELECT byte_size,
  (SELECT count(*) FROM trading_analysis_result_metrics m WHERE m.run_id=x.run_id),
  (SELECT count(*) FROM trading_analysis_result_memberships m WHERE m.run_id=x.run_id),
  (SELECT count(*) FROM trading_analysis_result_units u WHERE u.run_id=x.run_id)
FROM trading_analysis_results x WHERE run_id=$1`, runID).Scan(&bytes, &metrics, &memberships, &units); err != nil {
		t.Fatal(err)
	}
	rounded := func(from, to int) time.Duration { return reached[to].Sub(reached[from]).Round(time.Millisecond) }
	t.Logf("RESULT round=%d bytes=%d metrics=%d memberships=%d units=%d compute=%v receive=%v publish=%v ack=%v "+
		"idlePeak=%d peak=%d tables=%d walReceive=%d walPublish=%d", round, bytes, metrics, memberships, units,
		calculated.Round(time.Second), rounded(1, 2), rounded(2, 3), rounded(3, 4), idle, peak,
		r.number(t, size)-sizeBefore, walAt[2]-walBefore, walAt[3]-walAt[2])
}

// measureResultDeletion times the removal of every measured result by itself, which it takes back, and then the
// deletion of the whole Book through the Worker Main. Most of the latter is the Revision, not the results.
func (r submissionRig) measureResultDeletion(t *testing.T, real realCompute, erase func() (int64, error)) {
	t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var rows int64
	started := time.Now()
	for _, table := range []string{"result_acks", "result_pairs", "result_units", "result_memberships", "result_metrics",
		"result_chunks", "results"} {
		tag, err := tx.Exec(r.ctx, `DELETE FROM trading_analysis_`+table)
		if err != nil {
			t.Fatal(table, err)
		}
		rows += tag.RowsAffected()
	}
	results := time.Since(started)
	if err := tx.Rollback(r.ctx); err != nil {
		t.Fatal(err)
	}

	runs, err := erase()
	if err != nil {
		t.Fatal("admit the deletion", err)
	}
	started = time.Now()
	stop, _ := startWorkerMain(t, deletionWorkerValues(t, r.preparationRig, real.api.origin, real.certFile))
	defer stop()
	within(t, 20*time.Minute, "the Book deletion", func() bool {
		return r.number(t, `SELECT count(*) FROM trading_deletion_requests WHERE state='COMPLETED'`) == 1
	})
	t.Logf("DELETE runs=%d resultRows=%d results=%v book=%v", runs, rows, results.Round(time.Millisecond),
		time.Since(started).Round(time.Millisecond))
}
