package importcreate_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// Session, Book and Account deletion take the admitted Runs with them. The publication, the admissions and the
// deletion Workers are the ones production composes; only the external copies are stubbed.

const (
	bookRequestID    = deleteRequestID
	accountRequestID = deleteRequestID - 1
	sessionRequestID = deleteRequestID - 2
)

// runRig holds one admitted Run for each of three Sessions: two of the first Book and one of another Book.
type runRig struct {
	analysisRig
	second, third int64
	// runs and revisions are keyed by the request key of the Run: "first", "second", "third".
	runs      map[string]analysis.Run
	revisions map[string]string
}

func newRunRig(t *testing.T, otherBookAccount int64) runRig {
	t.Helper()
	r, second := publishTwoSessionsV2(t)
	r.installDeletion(t)
	third := r.publishInAnotherBook(t, otherBookAccount)
	a := openAnalysis(t, r, r.revisionOf(t, r.session))
	rig := runRig{analysisRig: a, second: second, third: third, runs: map[string]analysis.Run{},
		revisions: map[string]string{
			"first": a.revision, "second": r.revisionOf(t, second), "third": r.revisionOf(t, third),
		}}
	for _, name := range []string{"first", "second", "third"} {
		rig.runs[name] = a.mustAdmit(t, rig.on(name, name))
	}
	a.mustStore(t, 3, 3)

	return rig
}

// on is the command with the key for the Revision of the named Run.
func (r runRig) on(revision, key string) analysis.Command {
	cmd := r.command(key)
	cmd.RevisionID = r.revisions[revision]

	return cmd
}

// mustKeep checks that exactly the named Runs are left, each with its identity, Dispatch and key, and that the
// keys of the others stay behind without a Run and name the request that removed it.
func (r runRig) mustKeep(t *testing.T, kept []string, removedBy map[string]int64) {
	t.Helper()
	want := make([]int64, 0, len(kept))
	for _, name := range kept {
		want = append(want, r.runs[name].ID)
	}
	slices.Sort(want)
	for table, column := range map[string]string{
		"trading_analysis_runs": "id", "trading_analysis_run_identities": "id", "trading_analysis_dispatches": "run_id",
	} {
		var got []int64
		if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE(array_agg(`+column+` ORDER BY `+column+`),'{}') FROM `+table).
			Scan(&got); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s holds %v, want %v", table, got, want)
		}
	}
	for _, name := range kept {
		if n := r.number(t, `SELECT count(*) FROM trading_analysis_run_keys
WHERE request_key=$1 AND run_id=$2 AND deletion_request_id IS NULL`, name, r.runs[name].ID); n != 1 {
			t.Fatal("key of a kept Run", name)
		}
	}
	for name, request := range removedBy {
		if n := r.number(t, `SELECT count(*) FROM trading_analysis_run_keys
WHERE request_key=$1 AND run_id IS NULL AND deletion_request_id=$2`, name, request); n != 1 {
			t.Fatal("retired key", name, r.number(t, `SELECT COALESCE(max(deletion_request_id),0) FROM
trading_analysis_run_keys WHERE request_key=$1`, name))
		}
	}
	if n := r.number(t, `SELECT count(*) FROM trading_analysis_run_keys`); n != len(kept)+len(removedBy) {
		t.Fatal("keys", n)
	}
}

func (r runRig) number(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(r.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func (r runRig) counted(t *testing.T, request int64) int {
	t.Helper()

	return r.number(t, `SELECT analysis_run_count FROM trading_deletion_requests WHERE id=$1`, request)
}

func (r runRig) admitSessionDeletion(t *testing.T, session int64) error {
	t.Helper()
	admit, err := bootstrap.NewSessionDeletionAdmission(r.pool, r.runner, lockFixtureMember(r.resultRig),
		func(context.Context) (int64, error) { return sessionRequestID, nil })
	if err != nil {
		t.Fatal(err)
	}
	_, err = admit(r.ctx, sessiondelete.Command{OwnerID: owner, SessionID: session, Key: "run-session"}, 1)

	return err
}

func (r runRig) admitBookDeletion(t *testing.T) {
	t.Helper()
	bookdeletion.InstallAuthority(t, r.ctx, r.pool)
	r.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
	admit, err := bootstrap.NewBookDeletionAdmission(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	command := bookdelete.Command{OwnerID: strconv.FormatInt(owner, 10), BookID: strconv.FormatInt(r.book, 10), Key: "run-book"}
	if _, err := admit(r.ctx, command, 1, bookRequestID); err != nil {
		t.Fatal("admit Book deletion:", err)
	}
}

func (r runRig) admitAccountDeletion(t *testing.T) {
	t.Helper()
	var account int64
	if err := r.pool.QueryRow(r.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, r.book).Scan(&account); err != nil {
		t.Fatal(err)
	}
	admit, err := bootstrap.NewAccountDeletionAdmission(r.pool, r.runner, lockFixtureMember(r.resultRig))
	if err != nil {
		t.Fatal(err)
	}
	command := accountdelete.Command{OwnerID: owner, AccountID: account, Key: "run-account"}
	if _, err := admit(r.ctx, command, 1, accountRequestID); err != nil {
		t.Fatal("admit Account deletion:", err)
	}
}

type tick = func(context.Context, time.Duration) error

func (r runRig) sessionTick(t *testing.T) tick {
	t.Helper()
	worker, err := bootstrap.NewSessionDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}

	return deletion.NewBookCycle(worker, everythingAbsent()).Tick
}

func (r runRig) bookTick(t *testing.T) tick {
	t.Helper()
	worker, err := bootstrap.NewBookDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}

	return deletion.NewBookCycle(worker, everythingAbsent()).Tick
}

func (r runRig) accountTick(t *testing.T) tick {
	t.Helper()
	worker, err := bootstrap.NewAccountDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}

	return deletion.NewAccountCycle(worker, everythingAbsent()).Tick
}

// runScope is one kind of deletion of the second Session's scope.
type runScope struct {
	request      int64
	otherAccount int64
	admit        func(*testing.T, runRig)
	tick         func(runRig, *testing.T) tick
	kept         []string
	removed      []string
}

func runScopes() map[string]runScope {
	// The Account fixture of publishTwoSessionsV2; a Book added to it shares the Account.
	const sameAccount = 9223372036854775806

	return map[string]runScope{
		"Session": {sessionRequestID, sameAccount,
			func(t *testing.T, r runRig) {
				if err := r.admitSessionDeletion(t, r.second); err != nil {
					t.Fatal("admit Session deletion:", err)
				}
			},
			runRig.sessionTick, []string{"first", "third"}, []string{"second"}},
		"Book": {bookRequestID, sameAccount,
			func(t *testing.T, r runRig) { r.admitBookDeletion(t) },
			runRig.bookTick, []string{"third"}, []string{"first", "second"}},
		"Account": {accountRequestID, otherAccountID,
			func(t *testing.T, r runRig) { r.admitAccountDeletion(t) },
			runRig.accountTick, []string{"third"}, []string{"first", "second"}},
	}
}

func retiredBy(request int64, names []string) map[string]int64 {
	out := map[string]int64{}
	for _, name := range names {
		out[name] = request
	}

	return out
}

func TestAnalysisRunsFollowTheirDeletion(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			r := newRunRig(t, scope.otherAccount)
			scope.admit(t, r)
			if got := r.counted(t, scope.request); got != len(scope.removed) {
				t.Fatal("counted Runs", got)
			}

			r.drive(t, scope.request, scope.tick(r, t))

			r.mustKeep(t, scope.kept, retiredBy(scope.request, scope.removed))
			// A retired key cannot start another Run, and the deleted Revision stays deleted.
			for _, removed := range scope.removed {
				r.mustRefuse(t, r.on(scope.kept[0], removed), analysis.ErrPayloadConflict)
				if _, err := r.admit(r.ctx, r.on(removed, removed)); !errors.Is(err, analysis.ErrDeleted) &&
					!errors.Is(err, analysis.ErrNotFound) {
					t.Fatal("admission on a deleted Revision:", err)
				}
			}
			for _, kept := range scope.kept {
				if got := r.mustAdmit(t, r.on(kept, kept)); got.ID != r.runs[kept].ID {
					t.Fatalf("kept Run: %+v", got)
				}
			}
			r.mustKeep(t, scope.kept, retiredBy(scope.request, scope.removed))
		})
	}
}

// A Session deletion, a later Book deletion and a later Account deletion each counted the same Run. The other
// Book is deleted by the Account request itself.
func TestAnalysisRunsOfNestedDeletions(t *testing.T) {
	r := newRunRig(t, 9223372036854775806)
	if err := r.admitSessionDeletion(t, r.second); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	r.admitBookDeletion(t)
	r.admitAccountDeletion(t)
	for request, want := range map[int64]int{sessionRequestID: 1, bookRequestID: 2, accountRequestID: 3} {
		if got := r.counted(t, request); got != want {
			t.Fatal("counted Runs", request, got, want)
		}
	}

	// Each request waits for the narrower one, so they finish from the inside out.
	r.drive(t, sessionRequestID, r.sessionTick(t))
	r.mustKeep(t, []string{"first", "third"}, retiredBy(sessionRequestID, []string{"second"}))
	r.drive(t, bookRequestID, r.bookTick(t))
	r.drive(t, accountRequestID, r.accountTick(t))

	r.mustStore(t, 0, 3)
	if n := r.number(t, `SELECT count(*) FROM trading_analysis_run_keys
WHERE run_id IS NULL AND deletion_request_id IS NOT NULL`); n != 3 {
		t.Fatal("retired keys", n)
	}
}

// A Run that moved past admission, or an identity without a Run, may have left work outside the database. The
// deletion keeps waiting and removes nothing.
func TestAnalysisDeletionHoldsWhatItCannotProveGone(t *testing.T) {
	states := map[string]func(*testing.T, runRig){
		"running": func(t *testing.T, r runRig) {
			r.exec(t, `UPDATE trading_analysis_runs SET status='RUNNING',version=1 WHERE id=$1`, r.runs["second"].ID)
		},
		"failed": func(t *testing.T, r runRig) { r.finish(t, r.runs["second"].ID, "FAILED") },
		"completed": func(t *testing.T, r runRig) {
			r.finish(t, r.runs["second"].ID, "COMPLETED")
		},
		"identity without a Run": func(t *testing.T, r runRig) {
			r.exec(t, `INSERT INTO trading_analysis_run_identities(id,owner_member_id,trading_book_id) VALUES(1,$1,$2)`,
				owner, r.book)
		},
	}
	for name, scope := range runScopes() {
		for state, move := range states {
			// A Session deletion refuses such an identity at admission.
			if name == "Session" && state == "identity without a Run" {
				continue
			}
			t.Run(name+"/"+state, func(t *testing.T) {
				r := newRunRig(t, scope.otherAccount)
				move(t, r)
				scope.admit(t, r)
				before := r.analysisRows(t)
				step := scope.tick(r, t)
				for range 6 {
					if err := step(r.ctx, time.Second); err != nil {
						t.Fatal("tick:", err)
					}
				}

				var current string
				if err := r.pool.QueryRow(r.ctx, `SELECT state FROM trading_deletion_requests WHERE id=$1`,
					scope.request).Scan(&current); err != nil || current != "CANCELLING_JOBS" {
					t.Fatal("state", current, err)
				}
				if n := r.number(t, `SELECT count(*) FROM trading_deletion_checkpoints WHERE request_id=$1`,
					scope.request); n != 0 {
					t.Fatal("checkpoints", n)
				}
				if after := r.analysisRows(t); after != before {
					t.Fatalf("Analysis rows changed:\n%s\n%s", before, after)
				}
			})
		}
	}
}

func TestAnalysisSessionDeletionRefusesAnIdentityWithoutARun(t *testing.T) {
	r := newRunRig(t, 9223372036854775806)
	r.exec(t, `INSERT INTO trading_analysis_run_identities(id,owner_member_id,trading_book_id) VALUES(1,$1,$2)`,
		owner, r.book)
	if err := r.admitSessionDeletion(t, r.second); !errors.Is(err, sessiondelete.ErrUnavailable) {
		t.Fatal(err)
	}
	if n := r.number(t, `SELECT count(*) FROM trading_deletion_requests`); n != 0 {
		t.Fatal("requests", n)
	}
}

func (r runRig) analysisRows(t *testing.T) string {
	t.Helper()
	var rows string
	if err := r.pool.QueryRow(r.ctx, `
SELECT concat_ws('|',
  (SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM trading_analysis_run_identities x),
  (SELECT jsonb_agg(to_jsonb(x) ORDER BY x.id) FROM trading_analysis_runs x),
  (SELECT jsonb_agg(to_jsonb(x) ORDER BY x.run_id) FROM trading_analysis_dispatches x),
  (SELECT jsonb_agg(to_jsonb(x) ORDER BY x.request_key) FROM trading_analysis_run_keys x))`).Scan(&rows); err != nil {
		t.Fatal(err)
	}

	return rows
}

// The Run removal and the Record removal are one transaction: a Record failure after the Runs were removed
// brings them back, and the next attempt removes both.
func TestAnalysisRunRemovalRollsBackWithTheRecordPurge(t *testing.T) {
	for name, scope := range runScopes() {
		t.Run(name, func(t *testing.T) {
			r := newRunRig(t, scope.otherAccount)
			scope.admit(t, r)
			before := r.analysisRows(t)
			r.ddl(t, `CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'refused'; END $$;
CREATE TRIGGER refuse_delete BEFORE DELETE ON trading_ledger_revisions
FOR EACH ROW EXECUTE FUNCTION refuse_delete();`)

			step := scope.tick(r, t)
			var failed error
			for i := 0; i < 40 && failed == nil; i++ {
				failed = step(r.ctx, time.Second)
			}
			if failed == nil {
				t.Fatal("the refused removal did not fail a tick")
			}
			if after := r.analysisRows(t); after != before {
				t.Fatalf("Analysis rows changed:\n%s\n%s", before, after)
			}
			if n := r.number(t, `SELECT count(*) FROM trading_deletion_checkpoints
WHERE request_id=$1 AND component='PRIMARY_DATA'`, scope.request); n != 0 {
				t.Fatal("primary checkpoint", n)
			}

			r.ddl(t, `DROP TRIGGER refuse_delete ON trading_ledger_revisions`)
			// The failed attempt keeps its one-second lease until it expires.
			time.Sleep(1100 * time.Millisecond)
			r.drive(t, scope.request, step)
			r.mustKeep(t, scope.kept, retiredBy(scope.request, scope.removed))
		})
	}
}

// An admission that arrives while the Worker removes the Runs waits for it. A kept Revision is then admitted as
// before, a removed one is deleted, and a retired key is a conflict.
func TestAnalysisAdmissionWaitsForTheRunRemoval(t *testing.T) {
	for name, scope := range runScopes() {
		for _, tc := range []struct {
			name          string
			revision, key string
			want          error
		}{
			{"retired key on a kept Revision", scope.kept[0], scope.removed[0], analysis.ErrPayloadConflict},
			{"new key on a removed Revision", scope.removed[0], "late", analysis.ErrDeleted},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				r := newRunRig(t, scope.otherAccount)
				scope.admit(t, r)
				holder, release := r.pauseAfter(t, "DELETE", "trading_analysis_run_identities")
				step := scope.tick(r, t)
				worker := make(chan error, 1)
				go func() {
					var err error
					for i := 0; i < 80 && err == nil; i++ {
						err = step(r.ctx, time.Minute)
					}
					worker <- err
				}()
				r.mustQueue(t, holder, 1)
				admission := r.start(r.on(tc.revision, tc.key))
				r.mustQueue(t, holder, 2)
				release()

				if got := <-admission; !errors.Is(got.err, tc.want) {
					t.Fatalf("admission: %+v", got)
				}
				if err := <-worker; err != nil {
					t.Fatal("worker:", err)
				}
				if n := r.number(t, `SELECT count(*) FROM trading_deletion_requests WHERE state='COMPLETED'`); n != 1 {
					t.Fatal("completed", n)
				}
				r.mustKeep(t, scope.kept, retiredBy(scope.request, scope.removed))
			})
		}
	}
}
