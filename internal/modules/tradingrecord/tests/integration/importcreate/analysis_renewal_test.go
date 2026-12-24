package importcreate_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	preparecontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	trackcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	analysisprep "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// D13 unit U7: renewing the input grants of a job, starting its retries and cancelling it. The acceptance
// criteria are APG-A07 to APG-A11 of the design.

type renewalState struct {
	issuing, confirmed string
	// expected is the revision a sent and unconfirmed update expected, or -1.
	expected       int64
	expires        time.Time
	cancelAttempts int
	// cancelDelay is how long after its last write the cancellation is due, in seconds.
	cancelDelay float64
}

func (r trackingRig) renewal(t *testing.T, runID int64) renewalState {
	t.Helper()
	var out renewalState
	var expires *time.Time
	if err := r.pool.QueryRow(r.ctx, `
SELECT COALESCE(attempt_token,''),COALESCE(compute_attempt_token,''),COALESCE(update_expected_revision,-1),
  grant_expires_at,cancel_attempts,COALESCE(extract(epoch FROM cancel_next_at-updated_at),0)
FROM trading_analysis_dispatches WHERE run_id=$1`, runID).
		Scan(&out.issuing, &out.confirmed, &out.expected, &expires, &out.cancelAttempts, &out.cancelDelay); err != nil {
		t.Fatal(err)
	}
	if expires != nil {
		out.expires = *expires
	}

	return out
}

// expire makes the last issued grants older than their margin.
func (r trackingRig) expire(t *testing.T, runID int64) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_dispatches SET grant_expires_at=clock_timestamp()-interval '11 seconds'
WHERE run_id=$1`, runID)
}

// lapse ends a lease that a stopped tick left and makes the Dispatch due.
func (r trackingRig) lapse(t *testing.T, runID int64) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp(),
  lease_until=CASE WHEN lease_nonce IS NOT NULL THEN clock_timestamp() END WHERE run_id=$1`, runID)
}

func (r trackingRig) compose(t *testing.T, prepared *analysisprep.Preparation, grants *analysisprep.Grants,
) *tracking.Tracking {
	t.Helper()
	built, err := bootstrap.NewAnalysisTracking(r.pool, r.runner, prepared, grants,
		bootstrap.AnalysisTrackingSettings{
			ComputeOrigin: r.server.URL, ComputeRootCAs: r.settings.ComputeRootCAs, Credential: r.settings.Credential,
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(built.Close)

	return built
}

func (r trackingRig) computeJob(t *testing.T, runID int64, change func(map[string]any)) {
	t.Helper()
	r.compute.change(r.tracked(t, runID).job, change)
}

// startRetry runs the two polls of a failed attempt: the one that leaves it for its backoff and the one that
// sends the next.
func (r trackingRig) startRetry(t *testing.T, runID int64) {
	t.Helper()
	r.computeJob(t, runID, attemptFails)
	r.poll(t, nil)
	r.due(t, runID)
	r.poll(t, nil)
	r.due(t, runID)
}

var updateFields = []string{"deletionGeneration", "expectedAttemptToken", "expectedGrantRevision",
	"expectedInputHash", "expectedRetryCutoffAt", "ledgerRevisionContent", "mode", "nextAttemptToken",
	"reconciliationManifest", "versionSetHash"}

// computeUpdateCheck is what the grant update route of Compute requires of a body.
const computeUpdateCheck = `
import sys
sys.path.insert(0, sys.argv[1])
from refinvest.api.schemas.trading_analytics_jobs import UpdateAnalyticsGrantsTransport
UpdateAnalyticsGrantsTransport.model_validate_json(sys.stdin.buffer.read())
print("accepted")
`

// assertUpdate compares a sent update with the contract's fields and the pinned values of the Run.
func (r trackingRig) assertUpdate(t *testing.T, runID int64, call jobCall, mode, expected, next string, revision int) {
	t.Helper()
	body := call.body
	if got := sortedKeys(body); !slices.Equal(got, updateFields) {
		t.Fatal("fields", got)
	}
	var inputHash, versionSetHash string
	if err := r.pool.QueryRow(r.ctx, `
SELECT b.analysis_input_hash,r.analytics_version_set_hash
FROM trading_analysis_runs r JOIN trading_analysis_input_bindings b ON b.run_id=r.id WHERE r.id=$1`, runID).
		Scan(&inputHash, &versionSetHash); err != nil {
		t.Fatal(err)
	}
	cutoff, err := time.Parse(time.RFC3339Nano, body["expectedRetryCutoffAt"].(string))
	if call.credential != computeCredential || call.key == "" || call.jobID != r.tracked(t, runID).job ||
		body["mode"] != mode || body["expectedAttemptToken"] != expected || body["nextAttemptToken"] != next ||
		body["expectedGrantRevision"] != float64(revision) || body["deletionGeneration"] != float64(0) ||
		body["expectedInputHash"] != inputHash || body["versionSetHash"] != versionSetHash ||
		err != nil || cutoff.Format(time.RFC3339Nano) != "2026-12-25T01:02:03.456789Z" {
		t.Fatalf("update %s %v %v", call.jobID, body, err)
	}
	// Opt-in, like the create check.
	if source := os.Getenv("TRADING_REVIEW_TEST_COMPUTE_SRC"); source != "" {
		python := exec.CommandContext(t.Context(), "python", "-B", "-c", computeUpdateCheck, source)
		python.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
		python.Stdin = bytes.NewReader(call.raw)
		python.Dir = t.TempDir()
		output, err := python.CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != "accepted" {
			t.Fatalf("Compute update checks: %v\n%s", err, output)
		}
	}
}

func (r trackingRig) redeemBoth(t *testing.T, call analyticsCall, want int) {
	t.Helper()
	for _, role := range []string{ledgerFile, manifestFile} {
		if code := r.redeem(t, call, role); code != want {
			t.Fatal("redeem", role, code, want)
		}
	}
}

// APG-A07: a queued pair is replaced only after it expired, under the same attempt.
func TestAnalysisTrackingReplacesExpiredGrants(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	token := r.renewal(t, runID).issuing

	// Valid grants, and grants that expired within the margin, are left alone.
	r.poll(t, nil)
	r.due(t, runID)
	r.exec(t, `UPDATE trading_analysis_dispatches SET grant_expires_at=clock_timestamp()-interval '5 seconds'
WHERE run_id=$1`, runID)
	r.poll(t, nil)
	r.due(t, runID)
	if sent := r.compute.updated(); len(sent) != 0 {
		t.Fatal("updates before the expiry", len(sent))
	}

	r.expire(t, runID)
	r.poll(t, nil)
	sent := r.compute.updated()
	if len(sent) != 1 {
		t.Fatal("updates", len(sent))
	}
	r.assertUpdate(t, runID, sent[0], "REPLACE_QUEUED_GRANTS", token, token, 0)
	got, state := r.tracked(t, runID), r.renewal(t, runID)
	expires, err := time.Parse(time.RFC3339Nano, sent[0].body[ledgerFile].(map[string]any)["expiresAt"].(string))
	if err != nil || got.phase != "SUBMITTED" || !got.running() || got.attempt != 1 || got.grantRevision != 1 ||
		got.leased || got.delay != 5 || got.failures != 0 || got.waiting != "" || state.issuing != token ||
		state.confirmed != token || state.expected != -1 || !state.expires.Equal(expires.Truncate(time.Microsecond)) {
		t.Fatalf("replaced = %+v %+v %v", got, state, err)
	}
	r.redeemBoth(t, sent[0].analyticsCall, http.StatusOK)

	r.due(t, runID)
	r.poll(t, nil)
	if sent := r.compute.updated(); len(sent) != 1 {
		t.Fatal("updates of valid grants", len(sent))
	}
}

// A row from before the expiry was stored holds the grants of its create.
func TestAnalysisTrackingAssumesTheGrantsOfTheCreate(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	age := func(age time.Duration) {
		t.Helper()
		r.exec(t, `UPDATE trading_analysis_dispatches SET grant_expires_at=NULL,
  create_started_at=clock_timestamp()-make_interval(secs=>$2) WHERE run_id=$1`, runID, age.Seconds())
		r.due(t, runID)
		r.poll(t, nil)
	}

	age(inputgrant.Lifetime)
	if sent := r.compute.updated(); len(sent) != 0 {
		t.Fatal("updates within the margin", len(sent))
	}
	age(inputgrant.Lifetime + 11*time.Second)
	if sent := r.compute.updated(); len(sent) != 1 {
		t.Fatal("updates", len(sent))
	}
}

// APG-A07: a job that Compute claimed in between refuses the replacement, which harms nothing.
func TestAnalysisTrackingLeavesAClaimedJob(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	r.expire(t, runID)
	r.compute.renewWith(func(w http.ResponseWriter, update jobCall) bool {
		r.compute.change(update.jobID, inStatus("RUNNING"))
		status, body := r.compute.apply(update)
		answer(w, status, body)
		return true
	})
	r.poll(t, nil)
	got := r.tracked(t, runID)
	if got.phase != "SUBMITTED" || !got.running() || got.waiting != "GRANT_UPDATE_STALE" || got.failures != 1 ||
		got.delay < 5 || got.delay > 5.25 || got.grantRevision != 0 || got.leased {
		t.Fatalf("refused = %+v", got)
	}

	r.due(t, runID)
	r.poll(t, nil)
	got, state := r.tracked(t, runID), r.renewal(t, runID)
	if got.waiting != "" || got.failures != 0 || got.delay != 5 || state.expected != -1 ||
		len(r.compute.updated()) != 1 {
		t.Fatalf("claimed = %+v %+v", got, state)
	}
}

// APG-A08: a failed attempt is retried after its backoff under a new token, and only its grants work.
// APG-A10: after the last attempt nothing more is sent.
func TestAnalysisTrackingStartsARetry(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	created := r.compute.sent()[0]
	first := r.renewal(t, runID).issuing

	tokens := []string{first}
	for attempt, backoff := range []float64{1, 2} {
		r.computeJob(t, runID, attemptFails)
		r.poll(t, nil)
		got := r.tracked(t, runID)
		if got.phase != "SUBMITTED" || !got.running() || got.waiting != "RETRY_BACKOFF" || got.delay < backoff ||
			got.delay > backoff+0.25 || got.attempt != attempt+1 || len(r.compute.updated()) != attempt {
			t.Fatalf("failed attempt %d = %+v", attempt+1, got)
		}
		r.nothingDue(t)

		r.due(t, runID)
		r.poll(t, nil)
		sent := r.compute.updated()
		if len(sent) != attempt+1 {
			t.Fatal("updates", len(sent))
		}
		next := sent[attempt].body["nextAttemptToken"].(string)
		if next == "" || slices.Contains(tokens, next) {
			t.Fatal("next token is not new")
		}
		r.assertUpdate(t, runID, sent[attempt], "START_RETRY_ATTEMPT", tokens[attempt], next, attempt)
		tokens = append(tokens, next)

		got, state := r.tracked(t, runID), r.renewal(t, runID)
		if got.phase != "SUBMITTED" || !got.running() || got.attempt != attempt+2 || got.grantRevision != attempt+1 ||
			got.waiting != "" || got.delay != 5 || state.issuing != next || state.confirmed != next ||
			state.expected != -1 {
			t.Fatalf("retry = %+v %+v", got, state)
		}
		// The grants of the earlier attempt are not opened any more; those of the new one are.
		if attempt == 0 {
			r.redeemBoth(t, created, http.StatusNotFound)
		}
		r.redeemBoth(t, sent[attempt].analyticsCall, http.StatusOK)
		r.due(t, runID)
	}

	// Compute ends the job with the third failure, so there is no fourth attempt to ask for.
	r.expire(t, runID)
	r.computeJob(t, runID, failedJob("RETRY_EXHAUSTED", false))
	r.poll(t, nil)
	got := r.tracked(t, runID)
	if got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.failure != "RETRY_EXHAUSTED" || got.retryable ||
		got.cancelDue || len(r.compute.updated()) != 2 {
		t.Fatalf("exhausted = %+v", got)
	}
}

// APG-A10: the cutoff is Compute's to apply. A job it ended for it gets nothing, however old its grants are.
func TestAnalysisTrackingSendsNothingPastTheCutoff(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	r.computeJob(t, runID, attemptFails)
	r.poll(t, nil)
	r.due(t, runID)
	r.expire(t, runID)
	r.computeJob(t, runID, failedJob("RETRY_EXHAUSTED", false))
	r.poll(t, nil)

	if got := r.tracked(t, runID); got.run != "FAILED" || got.failure != "RETRY_EXHAUSTED" ||
		len(r.compute.updated()) != 0 || len(r.compute.cancelled()) != 0 {
		t.Fatalf("past the cutoff = %+v", got)
	}
	mustTrack(t, r.ctx, r.tracking.Cancel, false)
}

// APG-A09: a lost, delayed or repeated update is applied once, and the next status is what tells.
func TestAnalysisTrackingAppliesAnUpdateOnce(t *testing.T) {
	// once runs hook for the first update only.
	once := func(f *fakeAnalytics, hook func(http.ResponseWriter, jobCall) bool) {
		done := false
		f.renewWith(func(w http.ResponseWriter, update jobCall) bool {
			if done {
				return false
			}
			done = true
			return hook(w, update)
		})
	}
	lost := func(w http.ResponseWriter) bool { return disconnect(w, analyticsCall{}) }
	failed := func(t *testing.T) (trackingRig, int64) {
		t.Helper()
		r := newTrackingRig(t)
		runID := r.submitted(t, 0)
		r.computeJob(t, runID, attemptFails)
		r.poll(t, nil)
		r.due(t, runID)

		return r, runID
	}
	appliedOnce := func(t *testing.T, r trackingRig, runID int64, sends int) {
		t.Helper()
		got, state := r.tracked(t, runID), r.renewal(t, runID)
		var attempt, revision int
		r.computeJob(t, runID, func(job map[string]any) {
			attempt, revision = job["attempt"].(int), job["grantRevision"].(int)
		})
		if got.phase != "SUBMITTED" || !got.running() || got.attempt != 2 || got.grantRevision != 1 ||
			attempt != 2 || revision != 1 || state.expected != -1 || state.issuing != state.confirmed ||
			got.failures != 0 || got.waiting != "" || len(r.compute.updated()) != sends {
			t.Fatalf("applied = %+v %+v, Compute %d %d, sends %d", got, state, attempt, revision,
				len(r.compute.updated()))
		}
	}
	unknown := func(t *testing.T, r trackingRig, runID int64) renewalState {
		t.Helper()
		got, state := r.tracked(t, runID), r.renewal(t, runID)
		if got.phase != "SUBMITTED" || !got.running() || got.waiting != "GRANT_UPDATE_UNKNOWN" || got.failures != 1 ||
			got.delay < 5 || got.delay > 5.25 || got.leased || state.expected != 0 || state.issuing == state.confirmed {
			t.Fatalf("unknown = %+v %+v", got, state)
		}

		return state
	}

	t.Run("the answer is lost", func(t *testing.T) {
		r, runID := failed(t)
		once(r.compute, func(w http.ResponseWriter, update jobCall) bool {
			r.compute.apply(update)
			return lost(w)
		})
		r.poll(t, nil)
		unknown(t, r, runID)

		r.due(t, runID)
		r.poll(t, nil)
		appliedOnce(t, r, runID, 1)
	})

	t.Run("the request is lost", func(t *testing.T) {
		r, runID := failed(t)
		once(r.compute, func(w http.ResponseWriter, _ jobCall) bool { return lost(w) })
		r.poll(t, nil)
		state := unknown(t, r, runID)

		r.due(t, runID)
		r.poll(t, nil)
		sent := r.compute.updated()
		if len(sent) != 2 || sent[0].key == sent[1].key ||
			sent[0].body["nextAttemptToken"] != state.issuing || sent[1].body["nextAttemptToken"] != state.issuing {
			t.Fatal("resend", len(sent))
		}
		appliedOnce(t, r, runID, 2)
	})

	t.Run("the request arrives late", func(t *testing.T) {
		r, runID := failed(t)
		var held jobCall
		once(r.compute, func(w http.ResponseWriter, update jobCall) bool {
			held = update
			return lost(w)
		})
		r.poll(t, nil)
		r.due(t, runID)
		r.poll(t, nil)
		appliedOnce(t, r, runID, 2)

		if status, body := r.compute.apply(held); status != http.StatusConflict || body["code"] != "STALE_GRANT_UPDATE" {
			t.Fatal("late request", status, body)
		}
		r.due(t, runID)
		r.poll(t, nil)
		appliedOnce(t, r, runID, 2)
	})

	t.Run("the request arrives twice", func(t *testing.T) {
		r, runID := failed(t)
		once(r.compute, func(w http.ResponseWriter, update jobCall) bool {
			r.compute.apply(update)
			status, body := r.compute.apply(update)
			answer(w, status, body)
			return true
		})
		r.poll(t, nil)
		appliedOnce(t, r, runID, 1)
	})

	// A replacement that was not applied is sent again without waiting for another expiry.
	t.Run("a replacement is lost", func(t *testing.T) {
		r := newTrackingRig(t)
		runID := r.submitted(t, 0)
		r.expire(t, runID)
		once(r.compute, func(w http.ResponseWriter, _ jobCall) bool { return lost(w) })
		r.poll(t, nil)
		if state := r.renewal(t, runID); state.expected != 0 || !state.expires.After(time.Now()) {
			t.Fatalf("unknown = %+v", state)
		}

		r.due(t, runID)
		r.poll(t, nil)
		got, state := r.tracked(t, runID), r.renewal(t, runID)
		if len(r.compute.updated()) != 2 || got.grantRevision != 1 || got.attempt != 1 || state.expected != -1 ||
			got.failures != 0 {
			t.Fatalf("resent = %+v %+v", got, state)
		}
	})

	t.Run("resends slow down", func(t *testing.T) {
		r, runID := failed(t)
		r.compute.renewWith(func(w http.ResponseWriter, _ jobCall) bool {
			answer(w, http.StatusServiceUnavailable, computeError("TEMPORARY_DEPENDENCY_FAILURE"))
			return true
		})
		for index, delay := range []float64{5, 10, 20, 40} {
			r.poll(t, nil)
			if got := r.tracked(t, runID); got.failures != index+1 || got.delay < delay || got.delay > delay+0.25 ||
				got.attempt != 1 || !got.running() {
				t.Fatalf("failure %d = %+v", index+1, got)
			}
			r.due(t, runID)
		}
		r.compute.renewWith(nil)
		r.poll(t, nil)
		appliedOnce(t, r, runID, 5)
	})
}

// APG-A09: a lost COMMIT of any step of a sending poll leaves one application.
func TestAnalysisTrackingSurvivesALostCommitOfAnUpdate(t *testing.T) {
	// A sending poll commits its check, the intent, the expiry of its grants and the receipt.
	for name, number := range map[string]int{"intent": 2, "grant expiry": 3, "receipt": 4} {
		for sent, mode := range map[string]int32{
			"not sent": testpostgres.CommitNotSent, "hidden": testpostgres.CommitResponseHidden,
		} {
			t.Run(name+" "+sent, func(t *testing.T) {
				r := newTrackingRig(t)
				runID := r.submitted(t, 0)
				r.computeJob(t, runID, attemptFails)
				r.poll(t, nil)
				r.due(t, runID)

				losing, fault := r.losingPoll(t, number, mode)
				handled, err := losing.Poll(r.ctx)
				if !handled || !errors.Is(err, trackcontract.ErrUnavailable) || !fault() {
					t.Fatal(handled, err, fault())
				}
				// Only the lost receipt comes after the send.
				if got := len(r.compute.updated()); got != map[bool]int{true: 1, false: 0}[number == 4] {
					t.Fatal("sends before recovery", got)
				}
				r.lapse(t, runID)
				r.poll(t, nil)

				got, state := r.tracked(t, runID), r.renewal(t, runID)
				if got.attempt != 2 || got.grantRevision != 1 || state.expected != -1 ||
					state.issuing != state.confirmed || len(r.compute.updated()) != 1 || !got.running() {
					t.Fatalf("recovered = %+v %+v, sends %d", got, state, len(r.compute.updated()))
				}
			})
		}
	}
}

// APG-A09: neither the key nor the body of an update reaches the database or a log.
func TestAnalysisTrackingStoresNoSecretOfAnUpdate(t *testing.T) {
	var logs bytes.Buffer
	previous, output := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(output)
	})

	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	r.expire(t, runID)
	r.poll(t, nil)
	r.due(t, runID)
	r.compute.renewWith(func(w http.ResponseWriter, _ jobCall) bool { return disconnect(w, analyticsCall{}) })
	r.startRetry(t, runID)
	r.compute.renewWith(nil)
	r.poll(t, nil)

	var stored strings.Builder
	for _, table := range []string{"trading_analysis_dispatches", "trading_analysis_runs",
		"trading_analysis_input_bindings", "trading_analysis_input_files", "trading_analysis_input_grants"} {
		var rows string
		if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE(string_agg(row_to_json(t)::text,''),'') FROM `+table+` t`).
			Scan(&rows); err != nil {
			t.Fatal(err)
		}
		stored.WriteString(rows)
	}
	sent := r.compute.updated()
	if len(sent) < 3 || stored.Len() == 0 {
		t.Fatal("nothing to look for", len(sent))
	}
	secrets := []string{"trading.internal", inputgrant.RedemptionPath}
	for _, update := range sent {
		secrets = append(secrets, update.key)
		for _, role := range []string{ledgerFile, manifestFile} {
			uri := update.body[role].(map[string]any)["accessUri"].(string)
			secrets = append(secrets, uri, grantToken(uri))
		}
	}
	for index, secret := range secrets {
		if strings.Contains(stored.String(), secret) || strings.Contains(logs.String(), secret) {
			t.Fatal("secret stored or logged", index)
		}
	}
}

func (r preparationRig) removeInputs(t *testing.T) {
	t.Helper()
	removed := 0
	err := filepath.WalkDir(r.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		removed++
		return os.Remove(path)
	})
	if err != nil || removed != 2 {
		t.Fatal("removed input files", removed, err)
	}
}

// APG-A11: lost input files are made again with the same bytes, and the retry goes on.
func TestAnalysisTrackingRestoresInputForARetry(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	r.removeInputs(t)
	r.startRetry(t, runID)

	sent := r.compute.updated()
	if got := r.tracked(t, runID); len(sent) != 1 || got.attempt != 2 || !got.running() {
		t.Fatalf("restored = %+v, sends %d", got, len(sent))
	}
	// The redemption verifies the hash of what it reads.
	r.redeemBoth(t, sent[0].analyticsCall, http.StatusOK)
}

// APG-A11: a file that cannot be made again closes the Run and asks for the job to be cancelled.
func TestAnalysisTrackingFailsAnInputThatCannotBeRestored(t *testing.T) {
	for code, change := range map[string]string{
		"INPUT_CONTENT_HASH_MISMATCH":   `sha256=repeat('0',64)`,
		"INPUT_CONTENT_LENGTH_MISMATCH": `byte_size=byte_size+1`,
	} {
		t.Run(code, func(t *testing.T) {
			r := newTrackingRig(t)
			runID := r.submitted(t, 0)
			r.exec(t, `UPDATE trading_analysis_input_files SET `+change+` WHERE role='ledgerRevisionContent'`)
			r.removeInputs(t)
			r.expire(t, runID)
			r.poll(t, nil)

			got := r.tracked(t, runID)
			if got.phase != "TERMINAL_FAILURE" || got.run != "FAILED" || got.stage != "TERMINAL" || got.failure != code ||
				got.retryable || !got.cancelDue || got.leased || len(r.compute.updated()) != 0 {
				t.Fatalf("unrestorable = %+v", got)
			}

			// The Run is closed whatever the cancellation does.
			r.compute.stopWith(func(w http.ResponseWriter, _ jobCall) bool {
				answer(w, http.StatusInternalServerError, computeError("INTERNAL_ERROR"))
				return true
			})
			mustTrack(t, r.ctx, r.tracking.Cancel, true)
			after := r.tracked(t, runID)
			if after.run != "FAILED" || after.failure != code || after.runVersion != got.runVersion ||
				after.waiting != code || !after.cancelDue {
				t.Fatalf("after a failed cancellation = %+v", after)
			}
		})
	}
}

// A restore that only fails for now sends nothing and is tried again.
func TestAnalysisTrackingWaitsForInputItCannotRestoreYet(t *testing.T) {
	for name, restore := range map[string]preparecontract.Restore{
		"temporary": func(context.Context, int64) (preparecontract.Result, error) {
			return preparecontract.Result{}, preparecontract.ErrUnavailable
		},
		"obsolete under open parents": func(context.Context, int64) (preparecontract.Result, error) {
			return preparecontract.Result{State: preparecontract.Obsolete}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newTrackingRig(t)
			runID := r.submitted(t, 0)
			prepared := *r.preparation
			prepared.Restore = restore
			broken := r.compose(t, &prepared, r.grants)
			r.removeInputs(t)
			r.expire(t, runID)

			mustTrack(t, r.ctx, broken.Poll, true)
			got := r.tracked(t, runID)
			if got.phase != "SUBMITTED" || !got.running() || got.waiting != "GRANT_UPDATE_NOT_SENT" || got.leased ||
				got.delay < 5 || len(r.compute.updated()) != 0 {
				t.Fatalf("not restored = %+v", got)
			}
			r.due(t, runID)
			r.poll(t, nil)
			if got := r.tracked(t, runID); got.grantRevision != 1 || len(r.compute.updated()) != 1 {
				t.Fatalf("restored = %+v", got)
			}
		})
	}
}

// A tick whose lease ran out while it issued grants sends nothing.
func TestAnalysisTrackingSendsNothingForAStaleClaim(t *testing.T) {
	r := newTrackingRig(t)
	runID := r.submitted(t, 0)
	grants := *r.grants
	issue := grants.Issue
	grants.Issue = func(ctx context.Context, command inputgrant.IssueCommand) (inputgrant.Grants, error) {
		issued, err := issue(ctx, command)
		r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
		return issued, err
	}
	r.expire(t, runID)

	mustTrack(t, r.ctx, r.compose(t, r.preparation, &grants).Poll, true)
	if sent := r.compute.updated(); len(sent) != 0 {
		t.Fatal("sends", len(sent))
	}
}

// The response table of D13-5.
func TestAnalysisTrackingFollowsAnUpdateReply(t *testing.T) {
	r := newTrackingRig(t)
	impatient := r.tracker(t, r.pool, r.runner, 200*time.Millisecond)
	refuses := func(status int, code string) func(http.ResponseWriter, jobCall) bool {
		return func(w http.ResponseWriter, _ jobCall) bool {
			answer(w, status, computeError(code))
			return true
		}
	}
	receipt := func(name string, value any) func(http.ResponseWriter, jobCall) bool {
		return func(w http.ResponseWriter, update jobCall) bool {
			status, body := r.compute.apply(update)
			changed := maps(body)
			changed[name] = value
			answer(w, status, changed)
			return true
		}
	}
	type outcome struct {
		phase, waiting, failure string
		err                     error
	}
	kept := func(waiting string) outcome { return outcome{phase: "SUBMITTED", waiting: waiting} }
	stale, noAnswer := kept("GRANT_UPDATE_STALE"), kept("GRANT_UPDATE_UNKNOWN")
	refused := outcome{phase: "SUBMITTED", waiting: "COMPUTE_ACCESS_REFUSED", err: trackcontract.ErrAccessRefused}
	rejected := outcome{
		phase: "TERMINAL_FAILURE", waiting: "INTERNAL_ERROR", failure: "INTERNAL_ERROR", err: trackcontract.ErrDefect,
	}
	held := func(waiting string) outcome {
		return outcome{phase: "POLL_HELD", waiting: waiting, err: trackcontract.ErrPollHeld}
	}

	for index, tc := range []struct {
		name  string
		reply func(http.ResponseWriter, jobCall) bool
		want  outcome
		poll  trackcontract.Tick
	}{
		{name: "stale", reply: refuses(409, "STALE_GRANT_UPDATE"), want: stale},
		{name: "expired", reply: refuses(409, "INPUT_REFERENCE_EXPIRED"), want: stale},
		{name: "deleted only at Compute", reply: refuses(409, "RUN_DELETED"), want: held("COMPUTE_RUN_DELETED")},
		{name: "key conflict", reply: refuses(409, "IDEMPOTENCY_CONFLICT"), want: rejected},
		{name: "artifact conflict", reply: refuses(409, "ARTIFACT_IDENTITY_CONFLICT"), want: rejected},
		{name: "bad request", reply: refuses(400, "REQUEST_INVALID"), want: rejected},
		{name: "unprocessable", reply: refuses(422, "REQUEST_INVALID"), want: rejected},
		{name: "job not found", reply: refuses(404, "JOB_NOT_FOUND"), want: held("JOB_NOT_FOUND")},
		{name: "route absent", reply: func(w http.ResponseWriter, _ jobCall) bool {
			answer(w, 404, map[string]any{"detail": "Not Found"})
			return true
		}, want: refused},
		{name: "401", reply: refuses(401, "UNAUTHORIZED"), want: refused},
		{name: "403", reply: refuses(403, "FORBIDDEN"), want: refused},
		{name: "405", reply: refuses(405, "REQUEST_INVALID"), want: refused},
		{name: "unknown conflict", reply: refuses(409, "SOMETHING_ELSE"), want: noAnswer},
		{name: "400 without a code", reply: func(w http.ResponseWriter, _ jobCall) bool {
			answer(w, 400, map[string]any{"detail": "Bad Request"})
			return true
		}, want: noAnswer},
		{name: "500", reply: refuses(500, "INTERNAL_ERROR"), want: noAnswer},
		{name: "receipt of another job", reply: receipt("jobId", "job-other"), want: noAnswer},
		{name: "receipt of another mode", reply: receipt("mode", "START_RETRY_ATTEMPT"), want: noAnswer},
		{name: "receipt of another token", reply: receipt("attemptToken", "other"), want: noAnswer},
		{name: "receipt of another attempt", reply: receipt("attempt", 2), want: noAnswer},
		{name: "receipt of another revision", reply: receipt("grantRevision", 3), want: noAnswer},
		{name: "receipt of another status", reply: receipt("status", "RUNNING"), want: noAnswer},
		{name: "timeout", reply: func(http.ResponseWriter, jobCall) bool {
			time.Sleep(time.Second)
			return false
		}, want: noAnswer, poll: impatient.Poll},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.compute.renewWith(nil)
			runID := r.submitted(t, index)
			r.expire(t, runID)
			r.compute.renewWith(tc.reply)
			poll := r.tracking.Poll
			if tc.poll != nil {
				poll = tc.poll
			}
			handled, err := poll(r.ctx)
			if !handled || !errors.Is(err, tc.want.err) || (tc.want.err == nil) != (err == nil) {
				t.Fatal(handled, err)
			}

			got := r.tracked(t, runID)
			if got.phase != tc.want.phase || got.waiting != tc.want.waiting || got.failure != tc.want.failure ||
				got.cancelDue != (tc.want.failure != "") || got.leased ||
				(got.run == "FAILED") != (tc.want.failure != "") || got.retryable {
				t.Fatalf("after the reply = %+v", got)
			}
			// Keep it out of the way of the ticks of the later rows.
			r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day',
  cancel_next_at=NULL WHERE run_id=$1`, runID)
		})
	}
}

func mustTrack(t *testing.T, ctx context.Context, tick trackcontract.Tick, handled bool) {
	t.Helper()
	got, err := tick(ctx)
	if err != nil || got != handled {
		t.Fatalf("tick = %v, %v; want %v", got, err, handled)
	}
}

// closedRun is a Run that this service closed while its job was still running, with the cancellation due.
func (r trackingRig) closedRun(t *testing.T, index int) int64 {
	t.Helper()
	r.compute.observeWith(nil)
	runID := r.submitted(t, index)
	r.compute.observeWith(reports(func(job map[string]any) { job["expectedInputHash"] = strings.Repeat("a", 64) }))
	r.poll(t, trackcontract.ErrDefect)
	r.compute.observeWith(nil)
	if got := r.tracked(t, runID); got.run != "FAILED" || !got.cancelDue {
		t.Fatalf("closed = %+v", got)
	}

	return runID
}

func (r trackingRig) cancelNow(t *testing.T, runID int64) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_dispatches SET cancel_next_at=clock_timestamp() WHERE run_id=$1`, runID)
}

// D13-7: the job of a Run that this service closed is cancelled under one key.
func TestAnalysisTrackingCancelsTheJobOfAClosedRun(t *testing.T) {
	r := newTrackingRig(t)
	mustTrack(t, r.ctx, r.tracking.Cancel, false)
	runID := r.closedRun(t, 0)
	before := r.tracked(t, runID)

	mustTrack(t, r.ctx, r.tracking.Cancel, true)
	sent := r.compute.cancelled()
	if len(sent) != 1 || sent[0].jobID != before.job || sent[0].credential != computeCredential ||
		sent[0].key != "trading-analysis-cancel-"+strconv.FormatInt(runID, 10) || len(sent[0].raw) != 0 {
		t.Fatal("cancellations", len(sent))
	}
	var status any
	r.computeJob(t, runID, func(job map[string]any) { status = job["status"] })
	got, state := r.tracked(t, runID), r.renewal(t, runID)
	if status != "CANCELLED" || got.cancelDue || got.leased || state.cancelAttempts != 1 || got.run != "FAILED" ||
		got.runVersion != before.runVersion || got.failure != before.failure || got.waiting != before.waiting ||
		got.phase != "TERMINAL_FAILURE" {
		t.Fatalf("cancelled %v = %+v %+v", status, got, state)
	}
	mustTrack(t, r.ctx, r.tracking.Cancel, false)

	// A job that Compute does not have needs none.
	gone := r.closedRun(t, 1)
	r.compute.stopWith(func(w http.ResponseWriter, _ jobCall) bool {
		answer(w, http.StatusNotFound, computeError("JOB_NOT_FOUND"))
		return true
	})
	mustTrack(t, r.ctx, r.tracking.Cancel, true)
	if got := r.tracked(t, gone); got.cancelDue {
		t.Fatalf("job gone = %+v", got)
	}
}

// D13-7: eight attempts and no more, whatever each of them met.
func TestAnalysisTrackingStopsCancellingAfterEightAttempts(t *testing.T) {
	r := newTrackingRig(t)
	impatient := r.tracker(t, r.pool, r.runner, 200*time.Millisecond)
	runID := r.closedRun(t, 0)
	respond := func(status int, body map[string]any) func(http.ResponseWriter, jobCall) bool {
		return func(w http.ResponseWriter, _ jobCall) bool {
			answer(w, status, body)
			return true
		}
	}

	for index, tc := range []struct {
		reply func(http.ResponseWriter, jobCall) bool
		err   error
		tick  trackcontract.Tick
	}{
		{reply: respond(500, computeError("INTERNAL_ERROR"))},
		{reply: respond(409, computeError("JOB_STATE_CONFLICT"))},
		{reply: respond(401, computeError("UNAUTHORIZED")), err: trackcontract.ErrAccessRefused},
		{reply: respond(404, map[string]any{"detail": "Not Found"}), err: trackcontract.ErrAccessRefused},
		{reply: respond(202, map[string]any{"jobId": "job-other"})},
		{reply: func(w http.ResponseWriter, _ jobCall) bool { return disconnect(w, analyticsCall{}) }},
		{reply: func(http.ResponseWriter, jobCall) bool {
			time.Sleep(time.Second)
			return false
		}, tick: impatient.Cancel},
		{reply: respond(503, computeError("UNAVAILABLE"))},
	} {
		r.compute.stopWith(tc.reply)
		tick := r.tracking.Cancel
		if tc.tick != nil {
			tick = tc.tick
		}
		handled, err := tick(r.ctx)
		if !handled || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
			t.Fatal(index+1, handled, err)
		}

		got, state := r.tracked(t, runID), r.renewal(t, runID)
		delay := min(5*float64(int(1)<<index), 300)
		if state.cancelAttempts != index+1 || got.leased || got.run != "FAILED" || got.cancelDue != (index < 7) ||
			got.cancelDue && (state.cancelDelay < delay || state.cancelDelay > delay+0.25) {
			t.Fatalf("attempt %d = %+v %+v", index+1, got, state)
		}
		mustTrack(t, r.ctx, r.tracking.Cancel, false)
		if got.cancelDue {
			r.cancelNow(t, runID)
		}
	}
	// An attempt whose connection drops may be resent by net/http, which is harmless under the one key.
	sent := r.compute.cancelled()
	if len(sent) < 8 || slices.ContainsFunc(sent, func(call jobCall) bool { return call.key != sent[0].key }) {
		t.Fatal("cancellations", len(sent))
	}
}

// D13-7: two instances send one cancellation once, and a claim that lost its lease stores nothing.
func TestAnalysisTrackingClaimsACancellationOnce(t *testing.T) {
	r := newTrackingRig(t)
	other := r.tracker(t, r.other, r.secondRunner(t), 5*time.Second)
	runID := r.closedRun(t, 0)

	arrived, proceed := make(chan struct{}), make(chan struct{})
	first := true
	r.compute.stopWith(func(w http.ResponseWriter, _ jobCall) bool {
		if first {
			first = false
			close(arrived)
			<-proceed
		}
		answer(w, http.StatusInternalServerError, computeError("INTERNAL_ERROR"))
		return true
	})
	stale := make(chan error, 1)
	go func() {
		_, err := r.tracking.Cancel(r.ctx)
		stale <- err
	}()
	<-arrived

	mustTrack(t, r.ctx, other.Cancel, false)
	r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
	mustTrack(t, r.ctx, other.Cancel, true)
	reclaimed, state := r.tracked(t, runID), r.renewal(t, runID)

	close(proceed)
	if err := <-stale; err != nil {
		t.Fatal(err)
	}
	if got := r.tracked(t, runID); got != reclaimed || r.renewal(t, runID) != state || state.cancelAttempts != 2 {
		t.Fatalf("the stale claim wrote %+v over %+v", got, reclaimed)
	}
}

// D13-9: a deletion of the source sends nothing more and fails nothing, wherever it commits in a sending poll.
func TestAnalysisTrackingSendsNothingForADeletedSource(t *testing.T) {
	for name, scope := range scopeDeletions() {
		for when, sends := range map[string]int{
			"before the grants are issued": 0, "after the grants are issued": 0, "before Compute applies": 1,
			"after Compute applies": 1,
		} {
			t.Run(name+" "+when, func(t *testing.T) {
				preparation := newPreparationDeletionRig(t)
				erase := scope.admit(t, preparation.analysisRig)
				r := trackingOn(t, submissionOn(t, preparation))
				runID := r.submitted(t, 0)
				job := r.tracked(t, runID).job
				deleted := func() {
					if _, err := erase(); err != nil {
						t.Error(err)
					}
				}
				grants := *r.grants
				issue := grants.Issue
				grants.Issue = func(ctx context.Context, command inputgrant.IssueCommand) (inputgrant.Grants, error) {
					if when == "before the grants are issued" {
						deleted()
					}
					issued, err := issue(ctx, command)
					if when == "after the grants are issued" {
						deleted()
					}
					return issued, err
				}
				r.compute.renewWith(func(w http.ResponseWriter, update jobCall) bool {
					switch when {
					case "before Compute applies":
						deleted()
						answer(w, http.StatusConflict, computeError("RUN_DELETED"))
					case "after Compute applies":
						status, body := r.compute.apply(update)
						deleted()
						answer(w, status, body)
					}
					return true
				})
				r.expire(t, runID)
				mustTrack(t, r.ctx, r.compose(t, r.preparation, &grants).Poll, true)

				got := r.tracked(t, runID)
				if got.phase != "OBSOLETE" || !got.running() || got.job != job || got.leased || got.cancelDue ||
					len(r.compute.updated()) != sends {
					t.Fatalf("deleted = %+v, sends %d", got, len(r.compute.updated()))
				}
				r.due(t, runID)
				r.nothingDue(t)
			})
		}
	}
}
