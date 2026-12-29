package importcreate_test

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
)

func (r dispatchRig) mustRetry(t *testing.T, key string) string {
	t.Helper()
	view, err := r.retrier(t)(r.ctx, r.retryCommand(key))
	if err != nil || view.Status != "VALIDATING" {
		t.Fatalf("%+v %v", view, err)
	}
	run, _ := r.activeRun(t)
	return run
}

// The Workers handle a retried Run like a first one: the failure, the retry and the new submission are all real.
func TestWorkerSubmitsTheRetriedRunAsAnotherJobOfTheSameInput(t *testing.T) {
	r := newDispatchRig(t)
	r.compute.answer(func(w http.ResponseWriter, _ sentCreate) bool {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"code":"TRADING_REVIEW_CAPACITY_EXCEEDED"}`)
		return true
	})
	for range 5 {
		r.due(t)
		r.mustTick(t, true)
	}
	first, status := r.activeRun(t)
	if status != "PROCESSING_FAILED" {
		t.Fatal(status)
	}
	refused := r.compute.requests()

	r.compute.answer(nil)
	second := r.mustRetry(t, "retry-1")
	r.mustTick(t, true)
	r.mustTick(t, false)

	sent := r.compute.requests()
	if len(sent) != len(refused)+1 {
		t.Fatal(len(refused), len(sent))
	}
	before, after := sent[0], sent[len(sent)-1]
	if before.key == after.key || before.body["coreNormalizationRunId"] != first || after.body["coreNormalizationRunId"] != second ||
		before.body["attemptToken"] == after.body["attemptToken"] {
		t.Fatal("the retried Run was sent as the job of the failed one")
	}
	for _, name := range []string{"inputIdentity", "expectedInputSetHash", "resultSchemaVersion", "resultHashSpecificationVersion", "deletionGeneration"} {
		if before.body[name] == nil || !reflect.DeepEqual(before.body[name], after.body[name]) {
			t.Fatalf("%s changed: %v, %v", name, before.body[name], after.body[name])
		}
	}
	var states string
	if err := r.pool.QueryRow(r.ctx, `
SELECT string_agg(status,',' ORDER BY created_at) FROM trading_normalization_runs`).Scan(&states); err != nil || states != "TERMINAL_FAILURE,SUBMITTED" {
		t.Fatal(states, err)
	}
}

// A Worker that still transfers the result of the failed Run finds the retry in its place and publishes nothing.
func TestLateResultOfTheFailedRunIsNotPublished(t *testing.T) {
	r := newResultRig(t)
	first, _ := r.activeRun(t)
	var second string
	r.results.transfer = func(fetch int, _ http.ResponseWriter) bool {
		if fetch == 1 {
			r.failActiveRun(t)
			second = r.mustRetry(t, "retry-1")
		}
		return false
	}

	if _, err := r.receive(r.ctx); err != nil {
		t.Fatal(err)
	}
	active, status := r.activeRun(t)
	if second == "" || active != second || status != "VALIDATING" {
		t.Fatal(active, status)
	}
	if n := r.count(t, `SELECT count(*) FROM trading_ledger_revisions`); n != 0 {
		t.Fatal("the result of the failed Run was published")
	}
	for run, want := range map[string]string{first: "TERMINAL_FAILURE", second: "DISPATCH_PENDING"} {
		var got string
		if err := r.pool.QueryRow(r.ctx, `SELECT status FROM trading_normalization_runs WHERE id=$1::uuid`, run).Scan(&got); err != nil || got != want {
			t.Fatal(run, got, want, err)
		}
	}
	r.mustHaveNoSpool(t)
}

// newRetriedResultRig submits only the retry of a failed Run, and its result is ready.
func newRetriedResultRig(t *testing.T) (r resultRig, first string) {
	t.Helper()
	r = newResultRigAdmitting(t, normalizationrun.ResultPinV2, func(t *testing.T, d dispatchRig) {
		first = d.failActiveRun(t)
		d.mustRetry(t, "retry-1")
	})
	r.serve(t, documentOf(t, overlapV2Path, "first"), r.compute.requests()[0], r.current(t).job)
	return r, first
}

func TestRetriedRunPublishesTheRevision(t *testing.T) {
	r, first := newRetriedResultRig(t)
	r.mustReceive(t, true)
	second, status := r.activeRun(t)
	if status != "ACCEPTED" || second == first ||
		r.count(t, `SELECT count(*) FROM trading_ledger_revisions WHERE run_id='`+second+`'`) != 1 ||
		r.count(t, `SELECT count(*) FROM trading_normalization_runs WHERE id='`+first+`' AND status='TERMINAL_FAILURE'`) != 1 {
		t.Fatal(status, first, second)
	}
	if view, err := r.retrier(t)(r.ctx, r.retryCommand("retry-1")); err != nil || view.Status != "ACCEPTED" {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err := r.retrier(t)(r.ctx, r.retryCommand("retry-2")); !errors.Is(err, importretry.ErrStateConflict) {
		t.Fatal("an accepted Session was retried:", err)
	}
}

// A chain of Runs refers to itself, so a deletion has to take all of them together.
func TestDeletionTakesEveryRunOfARetriedSession(t *testing.T) {
	for name, erase := range map[string]func(resultRig, *testing.T){
		"Session": func(r resultRig, t *testing.T) { r.deleteSession(t, r.session) },
		"Book":    func(r resultRig, t *testing.T) { r.deleteBook(t) },
		"Account": func(r resultRig, t *testing.T) { r.deleteAccount(t) },
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := newRetriedResultRig(t)
			r.mustReceive(t, true)
			r.installDeletion(t)
			erase(r, t)

			for _, table := range []string{"trading_normalization_runs", "trading_normalization_attempts",
				"trading_normalization_dispatches", "trading_normalization_audit", "trading_ledger_revisions"} {
				if n := r.count(t, `SELECT count(*) FROM `+table); n != 0 {
					t.Fatal(table, n)
				}
			}
			if _, err := r.retrier(t)(r.ctx, r.retryCommand("retry-1")); err == nil {
				t.Fatal("a deleted Session was retried")
			}
		})
	}
}
