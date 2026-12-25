package importcreate_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	testpostgres "github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// Unit U11: publishing a sealed result, moving the Book's latest pointer and acknowledging the result to Compute.
// The acceptance criteria are ARP-A07 to ARP-A10 of the design.

// ackLog is what Compute got on its acknowledgement operation.
type ackLog struct {
	calls []ackCall
	// accepted is the first body Compute took of each job. Another one of the job conflicts.
	accepted map[string]string
	// reply may answer instead of the default by returning true. It runs after the default has recorded.
	reply func(http.ResponseWriter) bool
}

type ackCall struct{ job, key, body string }

// acknowledge judges a body as Compute does: against the descriptor, or against what it accepted before.
func (f *computeResults) acknowledge(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	job, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/trading-review/jobs/"), "/acknowledgement")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acks.calls = append(f.acks.calls, ackCall{job, r.Header.Get("Idempotency-Key"), string(raw)})
	if !ok || r.Header.Get("X-Internal-Api-Key") != computeCredential ||
		r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}

	conflict := false
	if before, repeated := f.acks.accepted[job]; repeated {
		conflict = before != string(raw)
	} else {
		var body map[string]any
		conflict = json.Unmarshal(raw, &body) != nil
		sent := f.results[job].descriptor
		for name, described := range map[string]string{"coreAnalysisRunId": "coreAnalysisRunId",
			"payloadId": "payloadId", "payloadSha256": "payloadSha256", "terminalResultHash": "resultHash",
			"attemptToken": "attemptToken"} {
			conflict = conflict || body[name] != sent[described]
		}
	}
	if !conflict {
		if f.acks.accepted == nil {
			f.acks.accepted = map[string]string{}
		}
		f.acks.accepted[job] = string(raw)
	}
	switch {
	case f.acks.reply != nil && f.acks.reply(w):
	case conflict:
		answer(w, http.StatusConflict, map[string]any{"code": "RESULT_HASH_MISMATCH"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *computeResults) replyWith(reply func(http.ResponseWriter) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acks.reply = reply
}

func (f *computeResults) acknowledged() []ackCall {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.acks.calls)
}

type ackState struct {
	status, disposition, job, key, raw, failure string
	failures                                    int
	leased                                      bool
	// delay is how long after its last write the acknowledgement is due, in seconds.
	delay float64
	body  map[string]any
}

// ack reads the only acknowledgement of a Run.
func (r receiptRig) ack(t *testing.T, runID int64) ackState {
	t.Helper()
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_result_acks WHERE run_id=$1`, runID); n != 1 {
		t.Fatal("acknowledgements", n)
	}
	var out ackState
	if err := r.pool.QueryRow(r.ctx, `SELECT status,disposition,job_id,ack_key,body_json,COALESCE(last_failure_code,''),
failures,lease_nonce IS NOT NULL,extract(epoch FROM next_attempt_at-updated_at)
FROM trading_analysis_result_acks WHERE run_id=$1`, runID).Scan(&out.status, &out.disposition, &out.job, &out.key,
		&out.raw, &out.failure, &out.failures, &out.leased, &out.delay); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out.raw), &out.body); err != nil {
		t.Fatal(err)
	}

	return out
}

func (r receiptRig) ackDue(t *testing.T, runID int64) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_result_acks SET next_attempt_at=clock_timestamp() WHERE run_id=$1`, runID)
}

func mustHandle(t *testing.T, r receiptRig, tick contract.Tick, want error) {
	t.Helper()
	handled, err := tick(r.ctx)
	if !handled || !errors.Is(err, want) || (want == nil) != (err == nil) {
		t.Fatalf("tick = %v, %v; want %v", handled, err, want)
	}
}

func mustRest(t *testing.T, r receiptRig, tick contract.Tick) {
	t.Helper()
	if handled, err := tick(r.ctx); handled || err != nil {
		t.Fatalf("tick = %v, %v; want nothing due", handled, err)
	}
}

// sealed takes a submitted Run to a sealed result.
func (r receiptRig) sealed(t *testing.T, runID int64) int64 {
	t.Helper()
	r.complete(t, runID, 0)
	r.receive(t, nil)
	if got := r.received(t, runID); got.stored != "SEALED" {
		t.Fatalf("sealed = %+v", got)
	}

	return runID
}

// publishNow publishes the sealed result of one Run.
func (r receiptRig) publishNow(t *testing.T, runID int64) {
	t.Helper()
	r.due(t, runID)
	mustHandle(t, r, r.publication.Publish, nil)
	if got := r.received(t, runID); !got.published() {
		t.Fatalf("published = %+v", got)
	}
}

// pointer is the latest analysis of the Run's Book; zero is none.
func (r receiptRig) pointer(t *testing.T, runID int64) int64 {
	t.Helper()
	var out int64
	if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE(b.latest_analysis_run_id,0) FROM trading_books b
JOIN trading_analysis_runs r ON r.trading_book_id=b.id WHERE r.id=$1`, runID).Scan(&out); err != nil {
		t.Fatal(err)
	}

	return out
}

func (s receiptState) published() bool {
	return s.stored == "PUBLISHED" && s.phase == "PUBLISHED" && s.run == "COMPLETED" && s.stage == "TERMINAL" &&
		s.completed && !s.leased && s.failure == "" && s.waiting == "" && s.receiveFailures == 0
}

func (s receiptState) stillSealed() bool {
	return s.stored == "SEALED" && s.phase == "RESULT_READY" && s.run == "RUNNING" && s.stage == "PERSISTING_RESULT" &&
		!s.completed
}

// The whole way of one result after its receipt. Compute is not asked before the acknowledgement, and the expiry of
// its payload no longer matters.
func TestAnalysisResultIsPublishedAndAcknowledged(t *testing.T) {
	r := newReceiptRig(t)
	mustRest(t, r, r.publication.Publish)
	mustRest(t, r, r.publication.Acknowledge)
	runID := r.completed(t, 0)
	// A result that is still to be received is not claimed for its publication.
	mustRest(t, r, r.publication.Publish)
	r.receive(t, nil)
	before := r.received(t, runID)
	r.exec(t, `UPDATE trading_analysis_dispatches SET result_expires_at=clock_timestamp()-interval '1 hour'
WHERE run_id=$1`, runID)
	r.results.with(nil, nil)

	mustRest(t, r, r.publication.Acknowledge)
	mustHandle(t, r, r.publication.Publish, nil)
	got := r.received(t, runID)
	if !got.published() || got.runVersion != before.runVersion+1 || got.rows != before.rows+1 {
		t.Fatalf("published = %+v, before %+v", got, before)
	}
	if n := r.count(t, `SELECT count(*) FROM trading_analysis_results s JOIN trading_analysis_runs r ON r.id=s.run_id
WHERE s.run_id=$1 AND s.published_at=r.completed_at AND r.updated_at=r.completed_at`, runID); n != 1 {
		t.Fatal("the result was not published at the completion of its Run")
	}
	if pointer := r.pointer(t, runID); pointer != runID {
		t.Fatal("pointer", pointer)
	}
	if calls := r.results.calls(); calls != 0 {
		t.Fatal("Compute was asked", calls, "times by a publication")
	}

	var publishedAt time.Time
	if err := r.pool.QueryRow(r.ctx, `SELECT published_at FROM trading_analysis_results WHERE run_id=$1`, runID).
		Scan(&publishedAt); err != nil {
		t.Fatal(err)
	}
	sent := r.results.results[got.job].descriptor
	want := map[string]any{
		"coreAnalysisRunId": strconv.FormatInt(runID, 10), "payloadId": sent["payloadId"],
		"payloadSha256": sent["payloadSha256"], "terminalResultHash": sent["resultHash"],
		"attemptToken": sent["attemptToken"], "deletionGeneration": 0.0, "disposition": "PERSISTED",
		"persistedAt": publishedAt.UTC().Format(time.RFC3339Nano),
	}
	ack := r.ack(t, runID)
	if !reflect.DeepEqual(ack.body, want) || ack.status != "PENDING" || ack.job != got.job || ack.delay != 0 {
		t.Fatalf("acknowledgement %+v, want %v", ack, want)
	}
	acceptedByCompute(t, ack.raw)

	mustHandle(t, r, r.publication.Acknowledge, nil)
	calls := r.results.acknowledged()
	if len(calls) != 1 || calls[0] != (ackCall{got.job, ack.key, ack.raw}) {
		t.Fatalf("sent %+v, want %+v", calls, ack)
	}
	if after := r.ack(t, runID); after.status != "ACKED" || after.leased || after.failure != "" || after.failures != 0 {
		t.Fatalf("acknowledged = %+v", after)
	}

	// The owner reads the completed Run with the result that was published.
	id := strconv.FormatInt(runID, 10)
	shown := r.serve(t).get(t, id, http.StatusOK, "")
	if shown["status"] != "COMPLETED" || shown["resultHash"] != sent["resultHash"] ||
		shown["evidenceHash"] != sent["evidenceHash"] || r.count(t, `SELECT count(*) FROM trading_analysis_results
WHERE run_id=$1 AND result_id::text=$2`, runID, shown["resultId"]) != 1 {
		t.Fatal("shown", shown)
	}

	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()`)
	r.nothingToReceive(t)
	mustRest(t, r, r.publication.Publish)
	mustRest(t, r, r.publication.Acknowledge)
}

// computeAckCheck is what the acknowledgement route of Compute does with a body before it reads its store.
const computeAckCheck = `
import sys
sys.path.insert(0, sys.argv[1])
from pydantic import TypeAdapter
from refinvest.api.schemas.trading_analytics_jobs import AcknowledgeAnalyticsTransport
from refinvest.api.schemas.trading_review_jobs import AcknowledgeTradingReviewJobTransport
body = TypeAdapter(AcknowledgeTradingReviewJobTransport | AcknowledgeAnalyticsTransport).validate_json(sys.stdin.buffer.read())
assert isinstance(body, AcknowledgeAnalyticsTransport)
print("accepted")
`

// acceptedByCompute is opt-in, like the checks of the create body.
func acceptedByCompute(t *testing.T, body string) {
	t.Helper()
	source := os.Getenv("TRADING_REVIEW_TEST_COMPUTE_SRC")
	if source == "" {
		t.Log("Compute acknowledgement validation not run: TRADING_REVIEW_TEST_COMPUTE_SRC is not set")
		return
	}
	validateWithCompute(t, source, computeAckCheck, []byte(body))
}

// ARP-A07: a publication whose statement fails leaves nothing behind, and the next one completes it.
func TestAnalysisPublicationIsAllOrNothing(t *testing.T) {
	r := newReceiptRig(t)
	r.ddl(t, `CREATE FUNCTION refuse_write() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'refused'; END $$;`)
	for index, tc := range []struct{ name, trigger string }{
		{"result", `BEFORE UPDATE ON trading_analysis_results`},
		{"run", `BEFORE UPDATE ON trading_analysis_runs`},
		{"pointer", `BEFORE UPDATE ON trading_books`},
		{"acknowledgement", `BEFORE INSERT ON trading_analysis_result_acks`},
		{"dispatch", `BEFORE UPDATE OF status ON trading_analysis_dispatches FOR EACH ROW WHEN (NEW.status='PUBLISHED')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID := r.sealed(t, r.submitted(t, index))
			before, pointer := r.received(t, runID), r.pointer(t, runID)
			if !strings.Contains(tc.trigger, "FOR EACH ROW") {
				tc.trigger += " FOR EACH ROW"
			}
			r.ddl(t, `CREATE TRIGGER refuse_write `+tc.trigger+` EXECUTE FUNCTION refuse_write()`)
			for failures := 1; failures <= 2; failures++ {
				r.due(t, runID)
				mustHandle(t, r, r.publication.Publish, contract.ErrUnavailable)
				got := r.received(t, runID)
				if !got.stillSealed() || got.rows != before.rows || got.runVersion != before.runVersion || got.leased ||
					got.waiting != "RESULT_PUBLICATION_UNAVAILABLE" || got.receiveFailures != failures ||
					got.delay < float64(5*failures) || got.delay > float64(5*failures+1) || r.pointer(t, runID) != pointer {
					t.Fatalf("after a refused write = %+v, before %+v", got, before)
				}
			}
			mustRest(t, r, r.publication.Publish)

			table := strings.Fields(tc.trigger[strings.Index(tc.trigger, " ON ")+4:])[0]
			r.ddl(t, `DROP TRIGGER refuse_write ON `+table)
			r.publishNow(t, runID)
			if pointer := r.pointer(t, runID); pointer != runID {
				t.Fatal("pointer", pointer)
			}
			r.ack(t, runID)
		})
	}
}

// ARP-A07: when the answer of the COMMIT is lost the stored state decides, so a result is published once.
func TestAnalysisPublicationSurvivesALostCommit(t *testing.T) {
	r := newReceiptRig(t)
	for index, tc := range []struct {
		name      string
		mode      int32
		published bool
		err       error
	}{
		{"not sent", testpostgres.CommitNotSent, false, contract.ErrUnavailable},
		{"answer lost", testpostgres.CommitResponseHidden, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID := r.sealed(t, r.submitted(t, index))
			publisher, fault := r.losingReceiver(t, 1, tc.mode)
			handled, err := publisher.Publish(r.ctx)
			if !handled || !fault() || !errors.Is(err, tc.err) || (tc.err == nil) != (err == nil) {
				t.Fatal("publish", handled, err, fault())
			}
			got := r.received(t, runID)
			if got.published() != tc.published || got.stillSealed() == tc.published {
				t.Fatalf("after the lost commit = %+v", got)
			}
			if !tc.published {
				r.publishNow(t, runID)
			}
			first := r.ack(t, runID)
			r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()`)
			mustRest(t, r, r.publication.Publish)
			if again := r.ack(t, runID); again.raw != first.raw || r.received(t, runID).runVersion != got.runVersion+
				map[bool]int64{true: 0, false: 1}[tc.published] {
				t.Fatalf("published again: %+v", again)
			}
		})
	}
}

// ARP-A07: two Workers publish one result once. One whose lease ran out while it waited for the locks writes nothing.
func TestAnalysisPublicationIsClaimedOnce(t *testing.T) {
	r := newReceiptRig(t)
	other := r.receiver(t, r.other, r.secondRunner(t))
	runID := r.sealed(t, r.submitted(t, 0))
	barrier, holder := r.heldBy(t, `SELECT id FROM trading_books WHERE id=$1 FOR UPDATE`, r.book)
	late := make(chan error, 1)
	go func() {
		_, err := r.publication.Publish(r.ctx)
		late <- err
	}()
	r.mustQueue(t, holder, 1)
	if handled, err := other.Publish(r.ctx); handled || err != nil {
		t.Fatal("a leased stage was claimed again", handled, err)
	}
	r.exec(t, `UPDATE trading_analysis_dispatches SET lease_until=clock_timestamp() WHERE run_id=$1`, runID)
	if err := barrier.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-late; err != nil {
		t.Fatal(err)
	}
	if got := r.received(t, runID); !got.stillSealed() || !got.leased || got.receiveFailures != 0 {
		t.Fatalf("after an expired lease = %+v", got)
	}

	if handled, err := other.Publish(r.ctx); !handled || err != nil {
		t.Fatal("publish", handled, err)
	}
	if got := r.received(t, runID); !got.published() {
		t.Fatalf("published = %+v", got)
	}
}

// ARP-A08: whichever of a publication and the admission of a deletion commits first, no result is published under a
// deletion, and the deletion leaves nothing of the Run.
func TestAnalysisPublicationAndDeletionAreOrdered(t *testing.T) {
	for _, order := range []string{"deletion first", "publication first"} {
		for name, scope := range runScopes() {
			t.Run(order+"/"+name, func(t *testing.T) {
				sent := newSentRig(t, scope.otherAccount)
				sent.sendAll(t)
				r := receiptOn(t, trackingOn(t, sent.s))
				r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'`)
				runID := r.sealed(t, sent.runs["second"].ID)

				if order == "deletion first" {
					scope.admit(t, sent.runRig)
					mustHandle(t, r, r.publication.Publish, nil)
					got := r.received(t, runID)
					if got.phase != "OBSOLETE" || got.run != "RUNNING" || got.completed || got.stored != "SEALED" || got.leased {
						t.Fatalf("published under a deletion = %+v", got)
					}
					ack := r.ack(t, runID)
					if ack.disposition != "DISCARDED_STALE" || ack.body["staleReason"] != "DELETED_GENERATION" ||
						ack.body["currentDeletionGeneration"] != 1.0 || ack.body["deletionGeneration"] != 0.0 ||
						ack.body["discardedAt"] == nil || len(ack.body) != 10 {
						t.Fatalf("acknowledgement %+v", ack)
					}
					acceptedByCompute(t, ack.raw)
					mustHandle(t, r, r.publication.Acknowledge, nil)
					mustRest(t, r, r.publication.Publish)
				} else {
					// The deletion queues behind a publication that has written everything but its Dispatch.
					holder, release := r.pauseAfterInsert(t, "trading_analysis_result_acks")
					published, admitted := make(chan error, 1), make(chan struct{})
					go func() {
						_, err := r.publication.Publish(r.ctx)
						published <- err
					}()
					r.mustQueue(t, holder, 1)
					go func() {
						defer close(admitted)
						scope.admit(t, sent.runRig)
					}()
					r.mustQueue(t, holder, 2)
					release()
					<-admitted
					if err := <-published; err != nil {
						t.Fatal(err)
					}
					if got := r.received(t, runID); !got.published() {
						t.Fatalf("published = %+v", got)
					}
				}

				sent.finishDeletion(t, scope.request, func() tick {
					return deletionTick(t, sent.analysisRig, name, sent.effects(t, 5*time.Second))
				}, nil)
				if n := r.count(t, resultRows, runID); n != 0 {
					t.Fatal("rows after the deletion", n)
				}
				if n := r.count(t, `SELECT count(*) FROM trading_books WHERE latest_analysis_run_id=$1`, runID); n != 0 {
					t.Fatal("the pointer names a deleted Run")
				}
				mustRest(t, r, r.publication.Acknowledge)
			})
		}
	}
}

// ARP-A09: the latest pointer takes a Run of the Book's latest Revision that was to be published as latest and was
// not admitted before the one it names. Every Run completes all the same.
func TestAnalysisPublicationMovesTheLatestPointer(t *testing.T) {
	const older, newer = "second", "newer"
	for name, tc := range map[string]struct {
		change string
		// publish is the order in which the Runs complete, and want what the pointer names after each.
		publish, want []string
	}{
		"in the order of admission":  {"", []string{older, newer}, []string{older, newer}},
		"against it":                 {"", []string{newer, older}, []string{newer, newer}},
		"a Run of an older Revision": {"", []string{"first", older}, []string{"", older}},
		"not to be the latest": {`UPDATE trading_analysis_runs SET publish_as_latest=FALSE WHERE id=$1`,
			[]string{newer, older}, []string{"", older}},
		"the Run ID orders one admission time": {`UPDATE trading_analysis_runs SET created_at=(SELECT s.created_at
FROM trading_analysis_runs s WHERE s.ledger_revision_id=trading_analysis_runs.ledger_revision_id AND s.id<>$1) WHERE id=$1`,
			[]string{newer, older}, []string{newer, newer}},
	} {
		t.Run(name, func(t *testing.T) {
			sent := newSentRig(t, 9223372036854775806)
			sent.admitMore(t, newer, "second", "2025-02-02")
			sent.sendAll(t)
			r := receiptOn(t, trackingOn(t, sent.s))
			if tc.change != "" {
				r.exec(t, tc.change, sent.runs[newer].ID)
			}
			r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'`)
			for i, run := range tc.publish {
				r.publishNow(t, r.sealed(t, sent.runs[run].ID))
				sent.mustPoint(t, r.book, tc.want[i])
			}
			sent.mustPoint(t, otherBookID, "")
		})
	}
}

// ARP-A09: a pointer to a Run of an earlier Revision gives way although that Run was admitted later. A Revision that
// is published while the publication waits for the Book is the latest one it sees.
func TestAnalysisPublicationSeesTheLatestRevision(t *testing.T) {
	sent := newSentRig(t, 9223372036854775806)
	sent.admitMore(t, "later", "first", "2025-02-02")
	sent.sendAll(t)
	r := receiptOn(t, trackingOn(t, sent.s))
	r.exec(t, `UPDATE trading_analysis_dispatches SET next_attempt_at=clock_timestamp()+interval '1 day'`)
	latest := func(revision string) string {
		return `UPDATE trading_books SET latest_ledger_revision_id='` + sent.revisions[revision] + `' WHERE id=$1`
	}

	r.exec(t, latest("first"), r.book)
	r.publishNow(t, r.sealed(t, sent.runs["first"].ID))
	sent.mustPoint(t, r.book, "first")

	r.sealed(t, sent.runs["later"].ID)
	barrier, holder := r.heldBy(t, latest("second"), r.book)
	published := make(chan error, 1)
	go func() {
		_, err := r.publication.Publish(r.ctx)
		published <- err
	}()
	r.mustQueue(t, holder, 1)
	if err := barrier.Commit(r.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-published; err != nil {
		t.Fatal(err)
	}
	if got := r.received(t, sent.runs["later"].ID); !got.published() {
		t.Fatalf("published = %+v", got)
	}
	sent.mustPoint(t, r.book, "first")

	r.exec(t, `UPDATE trading_analysis_runs SET created_at=created_at-interval '1 day' WHERE id=$1`,
		sent.runs["second"].ID)
	r.publishNow(t, r.sealed(t, sent.runs["second"].ID))
	sent.mustPoint(t, r.book, "second")
}

// A stage that is not the result the Dispatch waits for, or a pointer to no Run of the Book, is held as it is.
func TestAnalysisPublicationHoldsWhatDoesNotAgree(t *testing.T) {
	r := newReceiptRig(t)
	for index, tc := range []struct{ name, change string }{
		{"other payload", `UPDATE trading_analysis_results SET payload_id='payload-other' WHERE run_id=$1`},
		{"other hash", `UPDATE trading_analysis_results SET result_hash=repeat('0',64) WHERE run_id=$1`},
		{"later stage", `UPDATE trading_analysis_results SET claim_epoch=claim_epoch+10 WHERE run_id=$1`},
		{"other ledger", `UPDATE trading_analysis_runs SET ledger_content_hash=repeat('f',64) WHERE id=$1`},
		{"dangling pointer", `UPDATE trading_books SET latest_analysis_run_id=1 WHERE id=
(SELECT trading_book_id FROM trading_analysis_runs WHERE id=$1)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID := r.sealed(t, r.submitted(t, index))
			before := r.received(t, runID)
			r.exec(t, tc.change, runID)
			pointer := r.pointer(t, runID)
			mustHandle(t, r, r.publication.Publish, contract.ErrHeld)
			got := r.received(t, runID)
			if got.phase != "POLL_HELD" || got.run != "RUNNING" || got.waiting != "STORED_STATE_MISMATCH" || got.leased ||
				got.stored != "SEALED" || got.rows != before.rows || r.pointer(t, runID) != pointer {
				t.Fatalf("held = %+v, before %+v", got, before)
			}
			mustRest(t, r, r.publication.Publish)
		})
	}
}

// ARP-A10: every answer to an acknowledgement. None of them touches the published Run.
func TestAnalysisAcknowledgementFollowsTheAnswer(t *testing.T) {
	r := newReceiptRig(t)
	runID := r.sealed(t, r.submitted(t, 0))
	r.publishNow(t, runID)
	published, first := r.received(t, runID), r.ack(t, runID)
	code := func(status int, code string) func(http.ResponseWriter) bool {
		return func(w http.ResponseWriter) bool {
			answer(w, status, map[string]any{"code": code})
			return true
		}
	}
	plain := func(status int) func(http.ResponseWriter) bool {
		return func(w http.ResponseWriter) bool {
			w.WriteHeader(status)
			return true
		}
	}
	const waits = "PENDING"
	for _, tc := range []struct {
		name    string
		reply   func(http.ResponseWriter) bool
		expired bool
		status  string
		failure string
		err     error
	}{
		{"204", nil, false, "ACKED", "", nil},
		{"204 after the expiry", nil, true, "ACKED", "", nil},
		{"404 after the expiry", code(404, "RESULT_PAYLOAD_EXPIRED"), true, "EXPIRED", "ACK_RESOURCE_EXPIRED", nil},
		{"404 without a job after the expiry", code(404, "JOB_NOT_FOUND"), true, "EXPIRED", "ACK_RESOURCE_EXPIRED", nil},
		{"404 of another server after the expiry", plain(404), true, "EXPIRED", "ACK_RESOURCE_EXPIRED", nil},
		{"410 after the expiry", plain(410), true, "EXPIRED", "ACK_RESOURCE_EXPIRED", nil},
		{"404 before the expiry", code(404, "JOB_NOT_FOUND"), false, "HELD", "ACK_RESOURCE_MISSING", contract.ErrAcknowledgement},
		{"410 before the expiry", plain(410), false, "HELD", "ACK_RESOURCE_MISSING", contract.ErrAcknowledgement},
		{"409", code(409, "RESULT_HASH_MISMATCH"), false, "HELD", "ACK_CONFLICT", contract.ErrAcknowledgement},
		{"409 after the expiry", plain(409), true, "HELD", "ACK_CONFLICT", contract.ErrAcknowledgement},
		{"404 of another server", plain(404), false, waits, "COMPUTE_ACCESS_REFUSED", contract.ErrAccessRefused},
		{"401", plain(401), false, waits, "COMPUTE_ACCESS_REFUSED", contract.ErrAccessRefused},
		{"400", code(400, "REQUEST_INVALID"), false, waits, "ACK_REJECTED", contract.ErrAcknowledgement},
		{"503", code(503, "TEMPORARY_DEPENDENCY_FAILURE"), true, waits, "ACK_UNAVAILABLE", nil},
		{"200", plain(200), false, waits, "ACK_UNAVAILABLE", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.exec(t, `UPDATE trading_analysis_result_acks SET status='PENDING',failures=0,last_failure_code=NULL,
next_attempt_at=clock_timestamp(),payload_expires_at=clock_timestamp()+CASE WHEN $2 THEN interval '0' ELSE '1 hour' END
WHERE run_id=$1`, runID, tc.expired)
			r.results.replyWith(tc.reply)
			mustHandle(t, r, r.publication.Acknowledge, tc.err)

			got := r.ack(t, runID)
			if got.status != tc.status || got.failure != tc.failure || got.leased || got.raw != first.raw || got.key != first.key {
				t.Fatalf("acknowledgement = %+v", got)
			}
			if tc.status == waits && (got.failures != 1 || got.delay < 5 || got.delay > 6) {
				t.Fatalf("waits = %+v", got)
			}
			if tc.status != waits {
				r.ackDue(t, runID)
			}
			mustRest(t, r, r.publication.Acknowledge)
			if after := r.received(t, runID); after != published {
				t.Fatalf("the Run changed: %+v, was %+v", after, published)
			}
		})
	}
}

// ARP-A10: an acknowledgement whose answer is lost is sent again with the same bytes and key, with a stored backoff.
// Compute takes the repetition as done.
func TestAnalysisAcknowledgementIsRepeatedAsItWas(t *testing.T) {
	r := newReceiptRig(t)
	runID := r.sealed(t, r.submitted(t, 0))
	r.publishNow(t, runID)
	r.results.replyWith(func(http.ResponseWriter) bool { panic(http.ErrAbortHandler) })
	for i := range 8 {
		mustHandle(t, r, r.publication.Acknowledge, nil)
		got := r.ack(t, runID)
		if want := min(float64(int(5)<<i), 300); got.status != "PENDING" || got.failure != "ACK_UNAVAILABLE" ||
			got.failures != i+1 || got.delay < want || got.delay > want+1 {
			t.Fatalf("after %d lost answers = %+v", i+1, got)
		}
		mustRest(t, r, r.publication.Acknowledge)
		r.ackDue(t, runID)
	}
	r.results.replyWith(nil)
	mustHandle(t, r, r.publication.Acknowledge, nil)
	if got := r.ack(t, runID); got.status != "ACKED" {
		t.Fatalf("acknowledged = %+v", got)
	}
	calls := r.results.acknowledged()
	for _, call := range calls {
		if len(calls) < 9 || call != calls[0] {
			t.Fatalf("%d calls, %+v differs from %+v", len(calls), call, calls[0])
		}
	}
}

// ARP-A10: two Workers do not send one acknowledgement at the same time. The answer to a claim that another one
// replaced is dropped, and so is the one of a Run that a deletion removed.
func TestAnalysisAcknowledgementIsSettledByItsClaim(t *testing.T) {
	r := newReceiptRig(t)
	other := r.receiver(t, r.other, r.secondRunner(t))
	for index, tc := range []struct {
		name, change string
		want         string
	}{
		{"replaced", `UPDATE trading_analysis_result_acks SET lease_until=clock_timestamp() WHERE run_id=$1`, "PENDING"},
		{"removed", `DELETE FROM trading_analysis_result_acks WHERE run_id=$1`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runID := r.sealed(t, r.submitted(t, index))
			r.publishNow(t, runID)
			arrived, proceed := make(chan struct{}), make(chan struct{})
			var once sync.Once
			r.results.replyWith(func(w http.ResponseWriter) bool {
				held := false
				once.Do(func() { held = true })
				if !held {
					w.WriteHeader(http.StatusServiceUnavailable)
					return true
				}
				close(arrived)
				r.results.mu.Unlock()
				<-proceed
				r.results.mu.Lock()
				w.WriteHeader(http.StatusConflict)
				return true
			})
			late := make(chan error, 1)
			go func() {
				_, err := r.publication.Acknowledge(r.ctx)
				late <- err
			}()
			<-arrived
			if handled, err := other.Acknowledge(r.ctx); handled || err != nil {
				t.Fatal("a leased acknowledgement was claimed again", handled, err)
			}
			r.exec(t, tc.change, runID)
			if tc.want != "" {
				if handled, err := other.Acknowledge(r.ctx); !handled || err != nil {
					t.Fatal("reclaim", handled, err)
				}
			}
			close(proceed)
			if err := <-late; err != nil {
				t.Fatal("a dropped answer needs nobody:", err)
			}
			if tc.want != "" {
				if got := r.ack(t, runID); got.status != tc.want || got.failure != "ACK_UNAVAILABLE" || got.failures != 1 {
					t.Fatalf("acknowledgement = %+v", got)
				}
			}
			mustRest(t, r, r.publication.Acknowledge)
		})
	}
}

// ARP-A10: the result of another attempt than the confirmed one is discarded and its Run is held.
func TestAnalysisResultOfAnotherAttemptIsDiscarded(t *testing.T) {
	r := newReceiptRig(t)
	runID := r.completed(t, 0)
	job := r.tracked(t, runID).job
	r.results.mu.Lock()
	stale := r.results.results[job]
	current := stale.descriptor["attemptToken"]
	stale.descriptor = maps(stale.descriptor)
	stale.descriptor["attemptToken"] = "attempt-0"
	r.results.results[job] = stale
	r.results.mu.Unlock()

	r.receive(t, contract.ErrHeld)
	ack := r.ack(t, runID)
	want := map[string]any{
		"coreAnalysisRunId": strconv.FormatInt(runID, 10), "payloadId": stale.payloadID,
		"payloadSha256": stale.descriptor["payloadSha256"], "terminalResultHash": stale.descriptor["resultHash"],
		"attemptToken": "attempt-0", "deletionGeneration": 0.0, "disposition": "DISCARDED_STALE",
		"staleReason": "STALE_ATTEMPT", "currentAttemptToken": current, "discardedAt": ack.body["discardedAt"],
	}
	if at, err := time.Parse(time.RFC3339Nano, ack.body["discardedAt"].(string)); err != nil || time.Since(at) > time.Minute ||
		!reflect.DeepEqual(ack.body, want) {
		t.Fatalf("acknowledgement %+v, want %v", ack.body, want)
	}
	acceptedByCompute(t, ack.raw)
	if calls := r.results.calls(); calls != 1 {
		t.Fatal("a stale payload was asked for", calls)
	}
	mustHandle(t, r, r.publication.Acknowledge, nil)
	if got := r.ack(t, runID); got.status != "ACKED" {
		t.Fatalf("acknowledged = %+v", got)
	}
	if got := r.received(t, runID); got.phase != "POLL_HELD" || got.run != "RUNNING" || got.stored != "" {
		t.Fatalf("held = %+v", got)
	}
}

const pointerMigration = "0012_latest_analysis_run.sql"
