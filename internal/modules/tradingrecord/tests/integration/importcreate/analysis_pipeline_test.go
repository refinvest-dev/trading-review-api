package importcreate_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	trackcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
)

// Unit U12: every stage of a Run in the analysis mode of the Worker Main, and how a missing job is told from a
// Compute that does not have the routes. The run against a real Compute (ARP-A11) is in analysis_compute_test.go.

// computeRoutes is what Compute answers before a route: it refuses the method of an operation that only takes POST,
// and gives JOB_NOT_FOUND for every path under /trading-review/ that it does not have.
type computeRoutes struct {
	// absent is a Compute, or an address, without the routes of this service.
	absent atomic.Bool
}

func (c *computeRoutes) refuses(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case c.absent.Load():
		answer(w, http.StatusNotFound, computeError("JOB_NOT_FOUND"))
	case r.Method == http.MethodGet &&
		(strings.HasSuffix(r.URL.Path, "/cancellation") || strings.HasSuffix(r.URL.Path, "/acknowledgement")):
		answer(w, http.StatusMethodNotAllowed, computeError("REQUEST_INVALID"))
	default:
		return false
	}

	return true
}

// A wrong address or an old Compute answers as if the job were missing. That holds no Run, ends no cancellation and
// gives up no acknowledgement: each waits, and goes on once the address is right.
func TestAnalysisTellsAMissingRouteFromAMissingJob(t *testing.T) {
	r := newReceiptRig(t)
	waits := func(t *testing.T, runID int64, phase string) {
		t.Helper()
		if got := r.tracked(t, runID); got.phase != phase || got.run != "RUNNING" || got.leased ||
			got.waiting != "COMPUTE_ACCESS_REFUSED" {
			t.Fatalf("waits = %+v", got)
		}
	}

	runID := r.submitted(t, 0)
	r.compute.absent.Store(true)
	r.poll(t, trackcontract.ErrAccessRefused)
	waits(t, runID, "SUBMITTED")
	r.compute.absent.Store(false)

	// The route goes away between the status and the update that follows it.
	r.expire(t, runID)
	r.due(t, runID)
	r.compute.renewWith(func(w http.ResponseWriter, _ jobCall) bool {
		r.compute.absent.Store(true)
		answer(w, http.StatusNotFound, computeError("JOB_NOT_FOUND"))
		return true
	})
	r.poll(t, trackcontract.ErrAccessRefused)
	waits(t, runID, "SUBMITTED")
	r.compute.absent.Store(false)
	r.compute.renewWith(nil)
	r.due(t, runID)
	r.poll(t, nil)
	if updates := r.compute.updated(); len(updates) != 2 {
		t.Fatal("updates", len(updates))
	}

	r.complete(t, runID, 0)
	r.results.absent.Store(true)
	r.receive(t, contract.ErrAccessRefused)
	waits(t, runID, "RESULT_READY")
	r.results.absent.Store(false)
	r.due(t, runID)
	r.receive(t, nil)
	r.publishNow(t, runID)

	r.results.absent.Store(true)
	mustHandle(t, r, r.publication.Acknowledge, contract.ErrAccessRefused)
	if got := r.ack(t, runID); got.status != "PENDING" || got.failure != "COMPUTE_ACCESS_REFUSED" {
		t.Fatalf("acknowledgement = %+v", got)
	}
	r.results.absent.Store(false)
	r.ackDue(t, runID)
	mustHandle(t, r, r.publication.Acknowledge, nil)
	if got := r.ack(t, runID); got.status != "ACKED" {
		t.Fatalf("acknowledgement = %+v", got)
	}

	closed := r.closedRun(t, 1)
	r.compute.absent.Store(true)
	handled, err := r.tracking.Cancel(r.ctx)
	if !handled || err == nil || !r.tracked(t, closed).cancelDue {
		t.Fatal("a cancellation nobody took has ended", handled, err)
	}
	r.compute.absent.Store(false)
	r.cancelNow(t, closed)
	mustTrack(t, r.ctx, r.tracking.Cancel, true)
	if got := r.tracked(t, closed); got.cancelDue {
		t.Fatalf("cancelled = %+v", got)
	}
}

// oneCompute serves the jobs and the results of the rig at one address, as Compute does.
func (r receiptRig) oneCompute(t *testing.T) (origin, caFile string) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := req.URL.Path
		if strings.HasSuffix(path, "/result") || strings.HasPrefix(path, "/trading-review/terminal-payloads/") ||
			strings.HasPrefix(path, "/trading-review/jobs/") {
			r.results.ServeHTTP(w, req)
			return
		}
		r.compute.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)

	return server.URL, writeFixture(t, "compute.pem", certificatePEM(server.Certificate().Raw))
}

// finish ends the job of a Run at Compute, which is all that happens to it: nothing here touches the Run.
func (r receiptRig) finish(t *testing.T, runID int64) {
	t.Helper()
	jobID := r.tracked(t, runID).job
	r.compute.mu.Lock()
	job := maps(r.compute.storedJob(jobID))
	r.compute.mu.Unlock()
	result := r.resultOf(t, runID, job, 0)
	r.results.mu.Lock()
	r.results.results[jobID] = result
	r.results.mu.Unlock()
	r.compute.change(jobID, func(job map[string]any) {
		job["status"], job["terminalPayloadId"] = "COMPLETED", result.payloadID
		job["resultHash"] = result.descriptor["resultHash"]
	})
}

// The Worker Main alone takes a Run from its admission to an acknowledged result, past a failed attempt, a route that
// is not there and a restart, and says which Runs need a person.
func TestAnalysisWorkerMainPublishesAndAcknowledges(t *testing.T) {
	r := newReceiptRig(t)
	origin, caFile := r.oneCompute(t)
	values := analysisWorkerValues(t, r.preparationRig, origin, caFile, "https://trading-review.test")
	log := &capturedLog{listening: make(chan string, 2)}
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(log.String())
		}
	})
	stop, address := startWorkerMain(t, values, log)
	phase := func(runID int64, want string) func() bool {
		return func() bool { return r.tracked(t, runID).phase == want }
	}
	submitted := func(index int) int64 {
		runID := r.run(t, index)
		waitFor(t, "a confirmed job", phase(runID, "SUBMITTED"))
		return runID
	}
	acknowledged := func(runID int64) {
		t.Helper()
		waitFor(t, "an acknowledged result", func() bool {
			return r.count(t, `SELECT count(*) FROM trading_analysis_result_acks WHERE run_id=$1 AND status='ACKED'`,
				runID) == 1
		})
		if got := r.received(t, runID); !got.published() || r.ack(t, runID).disposition != "PERSISTED" {
			t.Fatalf("published = %+v", got)
		}
	}
	alerted := func(code string) func() bool {
		return func() bool { return strings.Contains(log.String(), `"code":"`+code+`"`) }
	}

	// The first attempt fails at Compute; the second one completes.
	first := submitted(0)
	r.compute.change(r.tracked(t, first).job, attemptFails)
	waitFor(t, "the second attempt", func() bool { return r.tracked(t, first).attempt == 2 })
	r.finish(t, first)
	acknowledged(first)
	if r.pointer(t, first) != first {
		t.Fatal("latest analysis", r.pointer(t, first))
	}
	waitFor(t, "readiness", func() bool { return healthStatus(address) == http.StatusOK })

	// A Compute without the routes is a fault of the deployment, and the Run goes on after it.
	second := submitted(1)
	r.compute.absent.Store(true)
	waitFor(t, "the access alert", alerted("compute_access_refused"))
	if got := r.tracked(t, second); got.phase != "SUBMITTED" || got.run != "RUNNING" {
		t.Fatalf("behind a missing route = %+v", got)
	}
	r.compute.absent.Store(false)
	r.finish(t, second)
	r.due(t, second)
	acknowledged(second)

	// A job that Compute lost is held: one alert at once, and the count from then on.
	lost := submitted(2)
	r.compute.mu.Lock()
	for key, job := range r.compute.jobs {
		if job["coreAnalysisRunId"] == strconv.FormatInt(lost, 10) {
			delete(r.compute.jobs, key)
		}
	}
	r.compute.mu.Unlock()
	waitFor(t, "the held Run", phase(lost, "POLL_HELD"))
	waitFor(t, "the held count", func() bool { return strings.Contains(log.String(), `"code":"poll_held","runs":1`) })

	// The job of a Run that this service closes is cancelled.
	closed := submitted(3)
	r.compute.change(r.tracked(t, closed).job, func(job map[string]any) {
		job["expectedInputHash"] = strings.Repeat("a", 64)
	})
	waitFor(t, "the closed Run", func() bool { return r.tracked(t, closed).run == "FAILED" })
	waitFor(t, "the cancellation", func() bool { return len(r.compute.cancelled()) == 1 })
	waitFor(t, "the defect alert", alerted("dispatch_defect"))

	// A download that runs at the stop is finished and sealed. Nothing is claimed after it, and the next Worker
	// publishes what was sealed without asking Compute for it again.
	last := submitted(4)
	delivering, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.results.with(nil, func(http.ResponseWriter, *http.Request, computeResult) bool {
		once.Do(func() { close(delivering) })
		<-release
		return false
	})
	r.finish(t, last)
	<-delivering
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		stop()
	}()
	waitFor(t, "the drain", func() bool { return strings.Contains(log.String(), `"msg":"draining"`) })
	close(release)
	<-stopped
	if got := r.received(t, last); !got.stillSealed() || got.leased {
		t.Fatalf("drained = %+v", got)
	}
	r.results.with(refusing(http.StatusInternalServerError, "X"), refusing(http.StatusInternalServerError, "X"))
	stop, _ = startWorkerMain(t, values, log)
	acknowledged(last)
	if calls := r.results.calls(); calls != 0 {
		t.Fatal("asked again for a sealed result", calls)
	}
	stop()

	for _, secret := range []string{computeCredential, "analysis-input-grants", "postgres://", "payload-", "job-"} {
		if strings.Contains(log.String(), secret) {
			t.Error("logged", secret)
		}
	}
}
