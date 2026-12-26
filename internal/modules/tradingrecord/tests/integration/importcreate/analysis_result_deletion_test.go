package importcreate_test

import (
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Unit U8: deletion removes the results and acknowledgements of the Runs it removes and keeps the Book's latest
// analysis pointer off them. No code publishes a result yet, so the tests write by SQL what reception and
// publication will store. The acceptance criteria are ARP-A01 and ARP-A02 of the design.

// resultRows counts everything stored of one Run's result and acknowledgements.
const resultRows = `SELECT
 (SELECT count(*) FROM trading_analysis_results WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_chunks WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_metrics WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_memberships WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_units WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_pairs WHERE run_id=$1)
+(SELECT count(*) FROM trading_analysis_result_acks WHERE run_id=$1)`

// admitMore admits another Run on the Revision of the named one. The period start makes its logical key.
func (r sentRig) admitMore(t *testing.T, name, revision, periodStart string) {
	t.Helper()
	cmd := r.on(revision, name)
	cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"`+periodStart+`T00:00:00Z"`)
	r.revisions[name], r.runs[name] = r.revisions[revision], r.mustAdmit(t, cmd)
}

// publish leaves the Run as the publication transaction will: COMPLETED with a PUBLISHED result and the
// PERSISTED acknowledgement still to send.
func (r sentRig) publish(t *testing.T, name string) {
	t.Helper()
	id := r.runs[name].ID
	r.terminalPayload(t, id, "PUBLISHED")
	r.exec(t, `UPDATE trading_analysis_runs SET status='COMPLETED',progress_stage='TERMINAL',publish_as_latest=TRUE,
completed_at=clock_timestamp(),updated_at=clock_timestamp(),version=version+1 WHERE id=$1`, id)
	r.storeResult(t, id, "PUBLISHED")
	r.storeAck(t, id, "attempt", "PERSISTED")
}

// stage leaves the Run as reception will before publication: a result that no reader sees.
func (r sentRig) stage(t *testing.T, name string) {
	t.Helper()
	id := r.runs[name].ID
	r.terminalPayload(t, id, "RESULT_READY")
	r.storeResult(t, id, "STAGING")
}

func (r sentRig) terminalPayload(t *testing.T, id int64, dispatch string) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_dispatches SET status=$2,terminal_payload_id='payload',
terminal_result_hash=repeat('a',64) WHERE run_id=$1`, id, dispatch)
}

func (r sentRig) storeResult(t *testing.T, id int64, status string) {
	t.Helper()
	r.exec(t, `INSERT INTO trading_analysis_results (run_id,result_id,status,claim_epoch,payload_id,byte_size,
payload_sha256,result_hash,evidence_hash,counts_json,section_digests_json,result_schema_version,
result_hash_specification_version,created_at,published_at)
VALUES ($1,$1,$2::text,1,'payload',4,repeat('b',64),repeat('a',64),repeat('c',64),'{}','[]',
'TRADING_ANALYTICS_RESULT_SCHEMA_V2','TRADING_ANALYTICS_RESULT_HASH_V2',clock_timestamp(),
CASE WHEN $2::text='PUBLISHED' THEN clock_timestamp() END)`, id, status)
	r.exec(t, `INSERT INTO trading_analysis_result_chunks (run_id,ordinal,content)
SELECT $1,n,'\x7b7d'::bytea FROM generate_series(0,1) n`, id)
	r.exec(t, `INSERT INTO trading_analysis_result_metrics (run_id,metric_id,projection_json) VALUES ($1,'metric','{}')`, id)
	r.exec(t, `INSERT INTO trading_analysis_result_memberships
(run_id,membership_id,sort_key,metric_id,role,review_unit_id,exclusion_reason)
VALUES ($1,'metric:unit:EXCLUDED:REASON','\x01','metric','EXCLUDED','unit','REASON')`, id)
	r.exec(t, `INSERT INTO trading_analysis_result_units (run_id,review_unit_id,sort_key,classified)
VALUES ($1,'unit','\x01',TRUE)`, id)
	r.exec(t, `INSERT INTO trading_analysis_result_pairs (run_id,ordinal,pair_json) VALUES ($1,0,'{}')`, id)
}

// storeAck writes one acknowledgement. A discarded result has one and no result rows.
func (r sentRig) storeAck(t *testing.T, id int64, attempt, disposition string) {
	t.Helper()
	r.exec(t, `INSERT INTO trading_analysis_result_acks (run_id,attempt_token,job_id,disposition,ack_key,body_json,
payload_expires_at,status,next_attempt_at,created_at,updated_at)
VALUES ($1,$2::text,'job',$3,$1::bigint::text||':'||$2::text,'{}',clock_timestamp()+interval '1 day','PENDING',
clock_timestamp(),clock_timestamp(),clock_timestamp())`, id, attempt, disposition)
}

// point sets the Book's latest analysis pointer to the named Run, or to null.
func (r sentRig) point(t *testing.T, book int64, name string) {
	t.Helper()
	var run *int64
	if name != "" {
		id := r.runs[name].ID
		run = &id
	}
	r.exec(t, `UPDATE trading_books SET latest_analysis_run_id=$2 WHERE id=$1`, book, run)
}

// mustPoint checks the pointer of the Book: the named Run, or null.
func (r sentRig) mustPoint(t *testing.T, book int64, name string) {
	t.Helper()
	var got *int64
	if err := r.pool.QueryRow(r.ctx, `SELECT latest_analysis_run_id FROM trading_books WHERE id=$1`, book).
		Scan(&got); err != nil {
		t.Fatal(err)
	}
	if name == "" {
		if got != nil {
			t.Fatal("pointer", *got, "want null")
		}
		return
	}
	if got == nil || *got != r.runs[name].ID {
		t.Fatal("pointer", got, "want", name, r.runs[name].ID)
	}
}

func (r sentRig) resultRowsOf(t *testing.T, names []string) []int {
	t.Helper()
	counts := make([]int, len(names))
	for i, name := range names {
		counts[i] = r.number(t, resultRows, r.runs[name].ID)
	}

	return counts
}

// ARP-A01: a Session, Book or Account deletion of completed Runs waits for Compute to confirm them absent, then
// removes every result row, staged ones included, and every acknowledgement. The sibling scope keeps its own.
func TestAnalysisDeletionRemovesResults(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			r := newSentRig(t, scope.otherAccount)
			r.admitMore(t, "staged", "second", "2025-02-02")
			r.sendAll(t)
			for _, run := range []string{"first", "second", "third"} {
				r.publish(t, run)
			}
			r.stage(t, "staged")
			r.storeAck(t, r.runs["second"].ID, "earlier attempt", "DISCARDED_STALE")
			r.point(t, r.book, "second")
			r.point(t, otherBookID, "third")
			removed := append(slices.Clone(scope.removed), "staged")
			all := []string{"first", "second", "third", "staged"}
			seeded := r.resultRowsOf(t, all)
			if slices.Contains(seeded, 0) {
				t.Fatal("a Run has no result rows", seeded)
			}

			scope.admit(t, r.runRig)
			asked := map[string]int{}
			var mu sync.Mutex
			r.s.compute.eraseWith(func(w http.ResponseWriter, call computeDeletion) bool {
				mu.Lock()
				defer mu.Unlock()
				asked[call.run]++
				if asked[call.run] > 1 {
					return false
				}
				answer(w, http.StatusOK, receiptOf(call, "PENDING"))
				return true
			})
			r.finishDeletion(t, scope.request, func() tick {
				return deletionTick(t, r.analysisRig, name, r.effects(t, 5*time.Second))
			}, func() {
				mu.Lock()
				defer mu.Unlock()
				for _, run := range removed {
					if asked[strconv.FormatInt(r.runs[run].ID, 10)] < 2 {
						if got := r.resultRowsOf(t, all); !slices.Equal(got, seeded) {
							t.Fatal("result rows removed before Compute confirmed", got)
						}
						return
					}
				}
			})

			for i, got := range r.resultRowsOf(t, all) {
				want := seeded[i]
				if slices.Contains(removed, all[i]) {
					want = 0
				}
				if got != want {
					t.Fatal("result rows of", all[i], got, "want", want)
				}
			}
			r.mustKeep(t, scope.kept, retiredBy(scope.request, removed))
			// The other Book's pointer stays. The Book of a Session deletion stays and takes the Run that is left;
			// the other deletions remove the Book with its pointer.
			if slices.Contains(scope.kept, "third") {
				r.mustPoint(t, otherBookID, "third")
			}
			if name == "Session" {
				r.mustPoint(t, r.book, "first")
			}
		})
	}
}

// ARP-A01: deleting only an original file keeps the result, its acknowledgement and the pointer.
func TestAnalysisResultsOutliveARawOnlyDeletion(t *testing.T) {
	r := newSentRig(t, 9223372036854775806)
	r.sendAll(t)
	r.publish(t, "second")
	r.point(t, r.book, "second")
	seeded := r.resultRowsOf(t, []string{"second"})

	r.deleteOriginal(t, r.second)

	if got := r.resultRowsOf(t, []string{"second"}); !slices.Equal(got, seeded) || seeded[0] == 0 {
		t.Fatal("result rows", got, "want", seeded)
	}
	r.mustPoint(t, r.book, "second")
}

// pointerRig has four Runs on the first Revision besides the one of the second, which is the Book's latest.
// "newer" was admitted after "first"; "unlisted" was not to be published as latest and "unfinished" has no
// result, both admitted after them.
func pointerRig(t *testing.T) sentRig {
	t.Helper()
	r := newSentRig(t, 9223372036854775806)
	r.admitMore(t, "newer", "first", "2025-02-02")
	r.admitMore(t, "unlisted", "first", "2025-02-03")
	r.admitMore(t, "unfinished", "first", "2025-02-04")
	r.sendAll(t)
	for minute, name := range []string{"first", "newer", "unlisted", "unfinished"} {
		r.admittedAt(t, name, minute)
	}

	return r
}

func (r sentRig) admittedAt(t *testing.T, name string, minute int) {
	t.Helper()
	r.exec(t, `UPDATE trading_analysis_runs SET created_at=timestamptz '2025-03-01T00:00:00Z'
+make_interval(mins=>$2) WHERE id=$1`, r.runs[name].ID, minute)
}

func (r sentRig) publishFirstRevision(t *testing.T) {
	t.Helper()
	for _, name := range []string{"first", "newer", "unlisted"} {
		r.publish(t, name)
	}
	r.exec(t, `UPDATE trading_analysis_runs SET publish_as_latest=FALSE WHERE id=$1`, r.runs["unlisted"].ID)
}

func (r sentRig) deleteSessionToEnd(t *testing.T, session int64) {
	t.Helper()
	if err := r.admitSessionDeletion(t, session); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	effects := r.effects(t, 5*time.Second)
	r.finishDeletion(t, sessionRequestID, func() tick {
		return deletionTick(t, r.analysisRig, "Session", effects)
	}, nil)
}

// ARP-A02: a Session deletion that removes the Run the pointer names gives it, in the same transaction, the
// completed Run of the Book's latest Revision that was admitted last and was to be published as latest, or null.
// A pointer to any other Run stays.
func TestAnalysisSessionDeletionMovesTheLatestPointer(t *testing.T) {
	const firstSession, secondSession = false, true
	for name, tc := range map[string]struct {
		arrange func(*testing.T, sentRig)
		pointer string
		deleted bool
		want    string
	}{
		"takes the Run admitted last": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
		}, "second", secondSession, "newer"},
		"admission time comes before the Run ID": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
			r.admittedAt(t, "first", 10)
		}, "second", secondSession, "first"},
		"the Run ID orders one admission time": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
			r.admittedAt(t, "newer", 0)
		}, "second", secondSession, "newer"},
		"null without a candidate": {func(t *testing.T, r sentRig) {
			r.publish(t, "unlisted")
			r.exec(t, `UPDATE trading_analysis_runs SET publish_as_latest=FALSE WHERE id=$1`, r.runs["unlisted"].ID)
			r.publish(t, "second")
		}, "second", secondSession, ""},
		"a pointer to another Run stays": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
		}, "first", secondSession, "first"},
		"null stays null": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
		}, "", secondSession, ""},
		"a Run of an older Revision gives way to the latest one": {func(t *testing.T, r sentRig) {
			r.publishFirstRevision(t)
			r.publish(t, "second")
		}, "newer", firstSession, "second"},
	} {
		t.Run(name, func(t *testing.T) {
			r := pointerRig(t)
			tc.arrange(t, r)
			r.point(t, r.book, tc.pointer)
			session := r.session
			if tc.deleted == secondSession {
				session = r.second
			}

			r.deleteSessionToEnd(t, session)

			r.mustPoint(t, r.book, tc.want)
		})
	}
}

// ARP-A02: the pointer moves in the transaction that removes the Runs and the Revision. A failure to move it
// leaves all of them.
func TestAnalysisPointerMoveRollsBackWithThePrimaryPurge(t *testing.T) {
	r := pointerRig(t)
	r.publishFirstRevision(t)
	r.publish(t, "second")
	r.point(t, r.book, "second")
	seeded := r.resultRowsOf(t, []string{"second"})
	r.ddl(t, `CREATE FUNCTION refuse_pointer() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'refused'; END $$;
CREATE TRIGGER refuse_pointer BEFORE UPDATE OF latest_analysis_run_id ON trading_books
FOR EACH ROW EXECUTE FUNCTION refuse_pointer();`)

	if err := r.admitSessionDeletion(t, r.second); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	effects := r.effects(t, 5*time.Second)
	step := func() tick { return deletionTick(t, r.analysisRig, "Session", effects) }
	var failed error
	for i := 0; i < 40 && failed == nil; i++ {
		r.hurry(t, sessionRequestID)
		failed = step()(r.ctx, time.Minute)
	}
	if failed == nil {
		t.Fatal("the refused pointer move did not fail a tick")
	}
	r.mustPoint(t, r.book, "second")
	if got := r.resultRowsOf(t, []string{"second"}); !slices.Equal(got, seeded) {
		t.Fatal("result rows", got, "want", seeded)
	}
	if n := r.number(t, `SELECT count(*) FROM trading_analysis_runs WHERE id=$1`, r.runs["second"].ID); n != 1 {
		t.Fatal("the Run is gone", n)
	}
	if n := r.number(t, `SELECT count(*) FROM trading_ledger_revisions WHERE import_session_id=$1`, r.second); n != 1 {
		t.Fatal("the Revision is gone", n)
	}

	r.ddl(t, `DROP TRIGGER refuse_pointer ON trading_books`)
	r.finishDeletion(t, sessionRequestID, step, nil)
	r.mustPoint(t, r.book, "newer")
}
