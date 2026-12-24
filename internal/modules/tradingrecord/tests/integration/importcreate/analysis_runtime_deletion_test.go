package importcreate_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	analysisdeletion "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// Unit U4: deletion removes the input files, bindings and grants of a Run that was never sent, and asks Compute
// to remove a sent one before it removes anything of it. The acceptance criteria are AIW-A23, A24, A05 and A30
// to A33 of the design.

// computeDeletion is one call of deleteTradingAnalyticsRuntime.
type computeDeletion struct {
	run, credential string
	body            map[string]any
}

// serveDeletion keeps a tombstone and drops the Run's jobs, then answers ABSENT unless erase answers.
func (f *fakeAnalytics) serveDeletion(w http.ResponseWriter, r *http.Request) {
	call := computeDeletion{
		run:        strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/trading-review/analytics-runs/"), "/deletion"),
		credential: r.Header.Get("X-Internal-Api-Key"),
	}
	raw, _ := io.ReadAll(r.Body)
	if json.Unmarshal(raw, &call.body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.deletions = append(f.deletions, call)
	if f.tombstones == nil {
		f.tombstones = map[string]bool{}
	}
	f.tombstones[call.run] = true
	reply := f.erase
	f.mu.Unlock()
	if reply != nil && reply(w, call) {
		return
	}

	f.mu.Lock()
	for key, job := range f.jobs {
		if job["coreAnalysisRunId"] == call.run {
			delete(f.jobs, key)
		}
	}
	f.mu.Unlock()
	answer(w, http.StatusOK, receiptOf(call, "ABSENT"))
}

func (f *fakeAnalytics) tombstoned(run any) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := run.(string)

	return f.tombstones[id]
}

func (f *fakeAnalytics) eraseWith(reply func(http.ResponseWriter, computeDeletion) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.erase = reply
}

func (f *fakeAnalytics) erased() []computeDeletion {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.deletions)
}

func receiptOf(call computeDeletion, state string) map[string]any {
	receipt := maps(call.body)
	receipt["coreAnalysisRunId"], receipt["state"] = call.run, state
	receipt["verifiedAbsentAt"], receipt["retryAfterSeconds"] = "2026-12-24T01:02:03Z", nil
	if state == "PENDING" {
		receipt["verifiedAbsentAt"], receipt["retryAfterSeconds"] = nil, 1
	}

	return receipt
}

// sentRig is the three Runs of runRig with the preparation and submission stages over a TLS Compute.
type sentRig struct {
	runRig
	s submissionRig
}

func newSentRig(t *testing.T, otherBookAccount int64) sentRig {
	t.Helper()
	r := newRunRig(t, otherBookAccount)

	return sentRig{runRig: r, s: submissionOn(t, preparationOn(t, r.analysisRig))}
}

// addSibling admits a second Run of the second Revision, which shares its files.
func (r sentRig) addSibling(t *testing.T) {
	t.Helper()
	cmd := r.on("second", "sibling")
	cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"2025-02-02T00:00:00Z"`)
	r.revisions["sibling"], r.runs["sibling"] = r.revisions["second"], r.mustAdmit(t, cmd)
}

func (r sentRig) prepareAll(t *testing.T) {
	t.Helper()
	for range len(r.runs) {
		mustTick(t, r.ctx, r.s.stages.Prepare, true)
	}
}

// effects are the Compute client and the file removal that bootstrap composes. Other external copies are stubbed.
func (r sentRig) effects(t *testing.T, timeout time.Duration) deletion.CleanupEffects {
	t.Helper()
	effects := r.s.fileEffects(t)
	purge, release, err := analysisdeletion.PrepareRuntimePurge(analysisdeletion.RuntimeOptions{
		Origin: r.s.server.URL, RootCAs: r.s.settings.ComputeRootCAs, Timeout: timeout,
		Credential: r.s.settings.Credential,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	effects.AnalysisRuntime = purge

	return effects
}

// fileEffects removes the files of a Revision for real.
func (r preparationRig) fileEffects(t *testing.T) deletion.CleanupEffects {
	t.Helper()
	legacy, release, err := recorddeletion.PrepareLegacyCopyPurge(recorddeletion.LegacyCopyOptions{
		RevisionArtifactRoot: t.TempDir(), AnalysisInputRoot: r.root, CoreWorkspaceRoot: r.workspace,
		CoreResultTempRoots: []string{t.TempDir()},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	effects := everythingAbsent()
	effects.LegacyCopy = legacy

	return effects
}

func deletionTick(t *testing.T, a analysisRig, kind string, effects deletion.CleanupEffects) tick {
	t.Helper()
	if kind == "Account" {
		worker, err := bootstrap.NewAccountDeletionWorker(a.pool, a.runner)
		if err != nil {
			t.Fatal(err)
		}
		return deletion.NewAccountCycle(worker, effects).Tick
	}
	compose := bootstrap.NewBookDeletionWorker
	if kind == "Session" {
		compose = bootstrap.NewSessionDeletionWorker
	}
	worker, err := compose(a.pool, a.runner)
	if err != nil {
		t.Fatal(err)
	}

	return deletion.NewBookCycle(worker, effects).Tick
}

// hurry makes a request claimable now, as if its backoff and lease had passed.
func (a analysisRig) hurry(t *testing.T, request int64) {
	t.Helper()
	a.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp(),
execution_lease_expires_at=CASE WHEN execution_lease_token IS NULL THEN NULL ELSE clock_timestamp() END
WHERE id=$1 AND state NOT IN ('COMPLETED','FAILED')`, request)
}

func (a analysisRig) requestState(t *testing.T, request int64) (state, failure string) {
	t.Helper()
	if err := a.pool.QueryRow(a.ctx, `SELECT state,COALESCE(failure_code,'') FROM trading_deletion_requests
WHERE id=$1`, request).Scan(&state, &failure); err != nil {
		t.Fatal(err)
	}

	return state, failure
}

// finishDeletion ticks until the request completes. before runs ahead of every tick.
func (a analysisRig) finishDeletion(t *testing.T, request int64, step func() tick, before func()) {
	t.Helper()
	for range 80 {
		if state, _ := a.requestState(t, request); state == "COMPLETED" {
			return
		}
		if before != nil {
			before()
		}
		a.hurry(t, request)
		if err := step()(a.ctx, time.Minute); err != nil {
			t.Fatal("tick:", err)
		}
	}
	state, failure := a.requestState(t, request)
	t.Fatal("deletion stopped at", state, failure)
}

// mustKeepFiles checks that each Revision of the three Sessions has its pair exactly when it is kept, in the
// store and on disk.
func (r sentRig) mustKeepFiles(t *testing.T, kept []string) {
	t.Helper()
	disk := r.s.onDisk(t)
	for _, name := range []string{"first", "second", "third"} {
		files := 0
		for path := range disk {
			if strings.HasPrefix(path, r.revisions[name]+"/") {
				files++
			}
		}
		rows := r.number(t, `SELECT count(*) FROM trading_analysis_input_files WHERE revision_id=$1::text::uuid`,
			r.revisions[name])
		want := 0
		if slices.Contains(kept, name) {
			want = 2
		}
		if files != want || rows != want {
			t.Fatal("files of", name, files, "rows", rows, "want", want)
		}
	}
}

// mustHaveNoRowsOf checks that nothing of the removed Runs is left to deliver or bind.
func (r sentRig) mustHaveNoRowsOf(t *testing.T, removed []string) {
	t.Helper()
	for _, name := range removed {
		if n := r.number(t, `SELECT (SELECT count(*) FROM trading_analysis_input_bindings WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_input_grants WHERE run_id=$1)`, r.runs[name].ID); n != 0 {
			t.Fatal("rows of", name, n)
		}
	}
}

// AIW-A23: a Run that was never sent does not hold a deletion. Its bindings and the files of its Revision go,
// files that two Runs share go once, and Compute is not asked.
func TestAnalysisDeletionRemovesRunsThatWereNeverSent(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			r := newSentRig(t, scope.otherAccount)
			r.addSibling(t)
			r.prepareAll(t)
			r.mustKeepFiles(t, []string{"first", "second", "third"})
			removed := append(slices.Clone(scope.removed), "sibling")

			scope.admit(t, r.runRig)
			effects := r.effects(t, 5*time.Second)
			r.finishDeletion(t, scope.request, func() tick { return deletionTick(t, r.analysisRig, name, effects) }, nil)

			if calls := r.s.compute.erased(); len(calls) != 0 {
				t.Fatal("Compute was asked about a Run it never got", len(calls))
			}
			r.mustKeep(t, scope.kept, retiredBy(scope.request, removed))
			r.mustKeepFiles(t, scope.kept)
			r.mustHaveNoRowsOf(t, removed)
		})
	}
}

// AIW-A24: a preparation that is still writing keeps the deletion from calling the files absent. It stores
// nothing and removes what it wrote, and the deletion completes afterwards.
func TestAnalysisDeletionWaitsForAWritingPreparation(t *testing.T) {
	r := newSentRig(t, 9223372036854775806)
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'
WHERE run_id<>$1`, r.runs["second"].ID)
	effects := r.effects(t, 5*time.Second)
	step := func() tick { return deletionTick(t, r.analysisRig, "Session", effects) }
	options := r.s.options(t)
	build := options.Build
	options.Build = func(ctx context.Context, cmd analyticsinput.Command, ledger, manifest io.Writer) (
		analyticsinput.Result, error,
	) {
		result, err := build(ctx, cmd, ledger, manifest)
		if admitErr := r.admitSessionDeletion(t, r.second); admitErr != nil {
			t.Error(admitErr)
		}
		for range 6 {
			r.hurry(t, sessionRequestID)
			if tickErr := step()(r.ctx, time.Minute); tickErr != nil {
				t.Error("tick:", tickErr)
			}
		}
		if state, _ := r.requestState(t, sessionRequestID); state != "CANCELLING_JOBS" {
			t.Error("deletion passed a live writer", state)
		}
		return result, err
	}

	r.s.mustEnd(t, assemble(t, options), r.runs["second"].ID, obsoleteResult)
	r.finishDeletion(t, sessionRequestID, step, nil)
	r.mustKeep(t, []string{"first", "third"}, retiredBy(sessionRequestID, []string{"second"}))
	r.mustKeepFiles(t, nil)
}

// AIW-A30: a sent Run, confirmed or not, keeps every row and file until Compute confirms it absent. PENDING is
// asked again, and each tick may be a new process.
func TestAnalysisDeletionConfirmsSentRunsAreAbsent(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			r := newSentRig(t, scope.otherAccount)
			r.prepareAll(t)
			second := strconv.FormatInt(r.runs["second"].ID, 10)
			r.s.compute.answerWith(func(w http.ResponseWriter, call analyticsCall) bool {
				return call.body["coreAnalysisRunId"] == second && disconnect(w, call)
			})
			for range 3 {
				r.s.submit(t, nil)
			}
			if name == "Session" {
				r.exec(t, `UPDATE trading_analysis_dispatches SET status='CREATE_HELD' WHERE run_id=$1`, r.runs["second"].ID)
			}
			if got := r.s.state(t, r.runs["second"].ID); got.job != "" || !got.fenced {
				t.Fatalf("unknown create = %+v", got)
			}

			scope.admit(t, r.runRig)
			asked := map[string]int{}
			var mu sync.Mutex
			r.s.compute.eraseWith(func(w http.ResponseWriter, call computeDeletion) bool {
				mu.Lock()
				defer mu.Unlock()
				asked[call.run]++
				if asked[call.run] > 2 {
					return false
				}
				answer(w, http.StatusOK, receiptOf(call, "PENDING"))
				return true
			})
			confirmed := func() bool {
				mu.Lock()
				defer mu.Unlock()
				return !slices.ContainsFunc(scope.removed, func(run string) bool {
					return asked[strconv.FormatInt(r.runs[run].ID, 10)] < 3
				})
			}
			r.finishDeletion(t, scope.request, func() tick {
				return deletionTick(t, r.analysisRig, name, r.effects(t, 5*time.Second))
			}, func() {
				if confirmed() {
					return
				}
				r.mustKeepFiles(t, []string{"first", "second", "third"})
				if n := r.number(t, `SELECT (SELECT count(*) FROM trading_analysis_runs)
+(SELECT count(*) FROM trading_analysis_input_bindings)`); n != 6 {
					t.Fatal("rows removed before Compute confirmed", n)
				}
				if n := r.number(t, `SELECT count(*) FROM trading_deletion_checkpoints
WHERE request_id=$1 AND component='COMPUTE_RUNTIME'`, scope.request); n != 0 {
					t.Fatal("Compute runtime checkpoint before ABSENT")
				}
			})

			generation := r.number(t, `SELECT deletion_generation FROM trading_deletion_requests WHERE id=$1`,
				scope.request)
			calls := r.s.compute.erased()
			if len(calls) != 3*len(scope.removed) {
				t.Fatal("deletion calls", len(calls))
			}
			for _, call := range calls {
				removed := slices.IndexFunc(scope.removed, func(run string) bool {
					return strconv.FormatInt(r.runs[run].ID, 10) == call.run
				})
				if removed < 0 || call.credential != computeCredential || len(call.body) != 3 ||
					call.body["ledgerRevisionId"] != r.revisions[scope.removed[removed]] ||
					call.body["deletionRequestId"] != strconv.FormatInt(scope.request, 10) ||
					call.body["deletionGeneration"] != float64(generation) || generation < 1 {
					t.Fatalf("deletion call %+v", call)
				}
			}
			r.mustKeep(t, scope.kept, retiredBy(scope.request, scope.removed))
			r.mustKeepFiles(t, scope.kept)
			r.mustHaveNoRowsOf(t, scope.removed)
			if n := r.number(t, `SELECT count(*) FROM trading_analysis_input_grants`); n != 2*len(scope.kept) {
				t.Fatal("grants of the kept Runs", n)
			}
		})
	}
}

// clientTimeout bounds one deletion call in the tests that let a reply come too late.
const clientTimeout = 2 * time.Second

// nonAnswers are replies that do not prove anything about the Run.
func nonAnswers() []func(http.ResponseWriter, computeDeletion) bool {
	return []func(http.ResponseWriter, computeDeletion) bool{
		// The response is lost after Compute applied the deletion.
		func(w http.ResponseWriter, _ computeDeletion) bool { return disconnect(w, analyticsCall{}) },
		func(w http.ResponseWriter, _ computeDeletion) bool {
			answer(w, http.StatusServiceUnavailable, map[string]any{"code": "TEMPORARY_DEPENDENCY_FAILURE"})
			return true
		},
		// The reply comes after the client gave up.
		func(w http.ResponseWriter, call computeDeletion) bool {
			time.Sleep(clientTimeout + 500*time.Millisecond)
			answer(w, http.StatusOK, receiptOf(call, "ABSENT"))
			return true
		},
		// A receipt of another request is no receipt.
		func(w http.ResponseWriter, call computeDeletion) bool {
			receipt := receiptOf(call, "ABSENT")
			receipt["deletionRequestId"] = "1"
			answer(w, http.StatusOK, receipt)
			return true
		},
	}
}

func conflict(w http.ResponseWriter, _ computeDeletion) bool {
	answer(w, http.StatusConflict, map[string]any{"code": "DELETION_IDENTITY_CONFLICT", "retryable": false})
	return true
}

func (r sentRig) mustStillHoldBoth(t *testing.T) {
	t.Helper()
	r.mustKeepFiles(t, []string{"first", "second", "third"})
	if n := r.number(t, `SELECT (SELECT count(*) FROM trading_analysis_runs)
+(SELECT count(*) FROM trading_analysis_input_bindings)`); n != 6 {
		t.Fatal("rows", n)
	}
	if n := r.number(t, `SELECT count(*) FROM trading_deletion_checkpoints`); n != 0 {
		t.Fatal("checkpoints", n)
	}
}

// sendAll takes every admitted Run to a confirmed Compute job.
func (r sentRig) sendAll(t *testing.T) {
	t.Helper()
	r.prepareAll(t)
	for range len(r.runs) {
		r.s.submit(t, nil)
	}
}

// AIW-A31: a refused identity holds the request without spending its retries and without stopping the other
// Runs. A lost response, a timeout, 503 or an unreadable receipt is retried, and fails the request only when the
// retries are used up. Nothing is removed by any of them.
func TestAnalysisDeletionKeepsRunsWithoutAnAbsenceReceipt(t *testing.T) {
	r := newSentRig(t, 9223372036854775806)
	r.sendAll(t)
	r.admitBookDeletion(t)
	effects := r.effects(t, clientTimeout)
	step := func() tick { return deletionTick(t, r.analysisRig, "Book", effects) }
	first := strconv.FormatInt(r.runs["first"].ID, 10)
	r.s.compute.eraseWith(func(w http.ResponseWriter, call computeDeletion) bool {
		return call.run == first && conflict(w, call)
	})

	refused := 0
	for range 12 {
		r.hurry(t, bookRequestID)
		err := step()(r.ctx, time.Minute)
		if err != nil && !errors.Is(err, bookdelete.ErrAnalysisRuntimeConflict) {
			t.Fatal("tick:", err)
		}
		if err == nil {
			continue
		}
		refused++
		var wait float64
		if err := r.pool.QueryRow(r.ctx, `SELECT extract(epoch FROM next_attempt_at-clock_timestamp())
FROM trading_deletion_requests WHERE id=$1 AND execution_lease_token IS NULL`, bookRequestID).Scan(&wait); err != nil ||
			wait < 30 || wait > 60 {
			t.Fatal("held for", wait, err)
		}
	}
	if state, failure := r.requestState(t, bookRequestID); refused < 2 || state != "CANCELLING_JOBS" || failure != "" {
		t.Fatal("refused", refused, state, failure)
	}
	if n := r.number(t, `SELECT count(*) FROM trading_analysis_book_deletion_tasks
WHERE runtime_verified_at IS NOT NULL AND run_id=$1`, r.runs["second"].ID); n != 1 {
		t.Fatal("the refused Run kept the other one waiting")
	}
	r.mustStillHoldBoth(t)

	// The fifth failure of the same request is terminal.
	replies := nonAnswers()
	for i := range len(replies) + 1 {
		r.s.compute.eraseWith(replies[i%len(replies)])
		r.hurry(t, bookRequestID)
		err := step()(r.ctx, time.Minute)
		var recorded *bookdelete.ExecutionFailure
		if !errors.As(err, &recorded) || recorded.Decision.Terminal != (i == len(replies)) {
			t.Fatalf("non-answer %d: %v", i, err)
		}
		r.mustStillHoldBoth(t)
	}
	if state, failure := r.requestState(t, bookRequestID); state != "FAILED" || failure != "DELETION_PARTIALLY_COMPLETED" {
		t.Fatal(state, failure)
	}
}

// AIW-A31: an Account request keeps its Runs through the same replies and completes once Compute answers.
func TestAnalysisAccountDeletionRecoversFromNonAnswers(t *testing.T) {
	r := newSentRig(t, otherAccountID)
	r.sendAll(t)
	r.admitAccountDeletion(t)
	effects := r.effects(t, clientTimeout)
	step := func() tick { return deletionTick(t, r.analysisRig, "Account", effects) }

	for i, reply := range append(nonAnswers(), conflict) {
		r.s.compute.eraseWith(reply)
		calls, failed := len(r.s.compute.erased()), error(nil)
		for range 8 {
			r.hurry(t, accountRequestID)
			failed = step()(r.ctx, time.Minute)
			if len(r.s.compute.erased()) > calls {
				break
			}
			// A connection that could not be made in time is a non-answer too, and the next tick asks again.
			if failed != nil && !errors.Is(failed, bookdelete.ErrAnalysisRuntimeUnavailable) {
				t.Fatal("tick without a call:", i, failed)
			}
		}
		if failed == nil {
			t.Fatal("non-answer was accepted", i)
		}
		if state, failure := r.requestState(t, accountRequestID); state != "CANCELLING_JOBS" || failure != "" {
			t.Fatal(state, failure)
		}
		r.mustStillHoldBoth(t)
	}

	r.s.compute.eraseWith(nil)
	r.finishDeletion(t, accountRequestID, step, nil)
	r.mustKeep(t, []string{"third"}, retiredBy(accountRequestID, []string{"first", "second"}))
	r.mustKeepFiles(t, []string{"third"})
}

// AIW-A32: the deletion admission and the send of a create in either order. A create that arrives or answers late
// makes nothing again.
func TestAnalysisDeletionAndSubmissionInBothOrders(t *testing.T) {
	// onlySecond leaves one Dispatch for the submit ticks: that of the Run a Session deletion removes.
	onlySecond := func(t *testing.T) (sentRig, func() tick) {
		r := newSentRig(t, 9223372036854775806)
		r.prepareAll(t)
		r.s.park(t, r.runs["first"].ID)
		r.s.park(t, r.runs["third"].ID)
		effects := r.effects(t, 5*time.Second)

		return r, func() tick { return deletionTick(t, r.analysisRig, "Session", effects) }
	}
	admit := func(t *testing.T, r sentRig) {
		t.Helper()
		if err := r.admitSessionDeletion(t, r.second); err != nil {
			t.Fatal("admit Session deletion:", err)
		}
	}
	mustBeRemoved := func(t *testing.T, r sentRig) {
		t.Helper()
		r.mustKeep(t, []string{"first", "third"}, retiredBy(sessionRequestID, []string{"second"}))
		r.mustKeepFiles(t, []string{"first", "third"})
		r.mustHaveNoRowsOf(t, []string{"second"})
		if n := r.s.compute.jobCount(); n != 0 {
			t.Fatal("jobs", n)
		}
	}

	t.Run("deletion admitted before the intent", func(t *testing.T) {
		r, step := onlySecond(t)
		admit(t, r)
		r.s.submit(t, nil)
		if got := r.s.state(t, r.runs["second"].ID); got.phase != "OBSOLETE" || got.fenced {
			t.Fatalf("%+v", got)
		}
		r.finishDeletion(t, sessionRequestID, step, nil)
		if len(r.s.compute.sent()) != 0 || len(r.s.compute.erased()) != 0 {
			t.Fatal("Compute was called")
		}
		mustBeRemoved(t, r)
	})

	for name, stored := range map[string]bool{
		"create stored after the deletion": false, "create answered after the deletion": true,
	} {
		t.Run(name, func(t *testing.T) {
			r, step := onlySecond(t)
			late := make(chan int, 1)
			arrived, release := r.s.holdFirst(t, func(w http.ResponseWriter, call analyticsCall, wait func()) bool {
				if stored {
					job := r.s.compute.store(call)
					wait()
					answer(w, http.StatusAccepted, job)
					late <- http.StatusAccepted
					return true
				}
				wait()
				if !r.s.compute.tombstoned(call.body["coreAnalysisRunId"]) {
					late <- http.StatusAccepted
					return false
				}
				late <- http.StatusConflict
				return refuse(http.StatusConflict, "RUN_DELETED")(w, call)
			})
			submitted := make(chan error, 1)
			go func() {
				_, err := r.s.stages.Submit(r.ctx)
				submitted <- err
			}()
			<-arrived
			admit(t, r)
			r.finishDeletion(t, sessionRequestID, step, nil)
			release()

			if err := <-submitted; err != nil {
				t.Fatal("late reply:", err)
			}
			if status := <-late; stored != (status == http.StatusAccepted) || len(r.s.compute.erased()) != 1 {
				t.Fatal("late create", status, len(r.s.compute.erased()))
			}
			mustBeRemoved(t, r)
		})
	}

	t.Run("answered between the admission and the Worker", func(t *testing.T) {
		r, step := onlySecond(t)
		arrived, release := r.s.holdFirst(t, func(_ http.ResponseWriter, _ analyticsCall, wait func()) bool {
			wait()
			return false
		})
		submitted := make(chan error, 1)
		go func() {
			_, err := r.s.stages.Submit(r.ctx)
			submitted <- err
		}()
		<-arrived
		admit(t, r)
		release()
		if err := <-submitted; err != nil {
			t.Fatal(err)
		}
		if got := r.s.state(t, r.runs["second"].ID); got.phase != "OBSOLETE" || !got.fenced || got.job == "" {
			t.Fatalf("%+v", got)
		}
		r.finishDeletion(t, sessionRequestID, step, nil)
		if len(r.s.compute.erased()) != 1 {
			t.Fatal("deletion calls", len(r.s.compute.erased()))
		}
		mustBeRemoved(t, r)
	})
}

// AIW-A33: when the commit of the recorded absence is lost, a later tick finds it recorded or asks again, and the
// deletion completes either way.
func TestAnalysisDeletionRecoversAnUnknownAbsenceCommit(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  int32
		calls int
	}{
		"commit not sent":      {testpostgres.CommitNotSent, 2},
		"commit response lost": {testpostgres.CommitResponseHidden, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSentRig(t, 9223372036854775806)
			r.sendAll(t)
			if err := r.admitSessionDeletion(t, r.second); err != nil {
				t.Fatal(err)
			}
			effects := r.effects(t, 5*time.Second)

			var lose atomic.Bool
			var wire *testpostgres.CommitWire
			var armed *testpostgres.CommitFaultConn
			settings := r.pool.Config()
			settings.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && lose.CompareAndSwap(true, false) {
					armed = wire.Arm(tc.mode, nil)
				}
			})
			wire = testpostgres.OpenCommitWire(t, r.ctx, settings)
			runner, err := database.NewRunner(wire.Pool, database.Options{
				CleanupTimeout: 3 * time.Second, ObserveCleanup: func(error) {},
			})
			if err != nil {
				t.Fatal(err)
			}
			faulty := r.analysisRig
			faulty.pool, faulty.runner = wire.Pool, runner
			// The next commit after the reply is the one that records it.
			r.s.compute.eraseWith(func(http.ResponseWriter, computeDeletion) bool {
				lose.Store(len(r.s.compute.erased()) == 1)
				return false
			})

			var lost error
			for i := 0; i < 8 && lost == nil; i++ {
				r.hurry(t, sessionRequestID)
				lost = deletionTick(t, faulty, "Session", effects)(r.ctx, time.Minute)
			}
			if !errors.Is(lost, bookdelete.ErrLeaseOutcomeUnknown) || armed == nil || !armed.Triggered() {
				t.Fatal("lost commit:", lost)
			}

			r.finishDeletion(t, sessionRequestID, func() tick { return deletionTick(t, r.analysisRig, "Session", effects) }, nil)
			if n := len(r.s.compute.erased()); n != tc.calls {
				t.Fatal("deletion calls", n, "want", tc.calls)
			}
			r.mustKeep(t, []string{"first", "third"}, retiredBy(sessionRequestID, []string{"second"}))
			r.mustKeepFiles(t, []string{"first", "third"})
		})
	}
}

// AIW-A24: a Session, a Book and an Account deletion over the same sent Runs. The Account asks about a Run whose
// Book has its own request too, and each file goes once.
func TestAnalysisNestedDeletionsOfSentRuns(t *testing.T) {
	r := newSentRig(t, 9223372036854775806)
	r.sendAll(t)
	if err := r.admitSessionDeletion(t, r.second); err != nil {
		t.Fatal(err)
	}
	r.admitBookDeletion(t)
	r.admitAccountDeletion(t)
	effects := r.effects(t, 5*time.Second)
	step := func(kind string) func() tick {
		return func() tick { return deletionTick(t, r.analysisRig, kind, effects) }
	}
	askedBy := func(request int64) []string {
		var runs []string
		for _, call := range r.s.compute.erased() {
			if call.body["deletionRequestId"] == strconv.FormatInt(request, 10) {
				runs = append(runs, call.run)
			}
		}
		return runs
	}

	first := strconv.FormatInt(r.runs["first"].ID, 10)
	for range 8 {
		r.hurry(t, accountRequestID)
		if err := step("Account")()(r.ctx, time.Minute); err != nil {
			t.Fatal("tick:", err)
		}
		if slices.Contains(askedBy(accountRequestID), first) {
			break
		}
	}
	if !slices.Contains(askedBy(accountRequestID), first) {
		t.Fatal("the Account did not ask about the Run", askedBy(accountRequestID))
	}

	r.finishDeletion(t, sessionRequestID, step("Session"), nil)
	r.finishDeletion(t, bookRequestID, step("Book"), nil)
	r.finishDeletion(t, accountRequestID, step("Account"), nil)

	r.mustStore(t, 0, 3)
	r.mustKeepFiles(t, nil)
	if n := r.number(t, `SELECT (SELECT count(*) FROM trading_analysis_input_bindings)
+(SELECT count(*) FROM trading_analysis_input_grants)`); n != 0 {
		t.Fatal("rows", n)
	}
	if len(askedBy(sessionRequestID)) != 1 || len(askedBy(bookRequestID)) != 1 {
		t.Fatal("calls", askedBy(sessionRequestID), askedBy(bookRequestID))
	}
}
