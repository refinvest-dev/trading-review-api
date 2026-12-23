package importcreate_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
)

// A deletion admission and an analysis admission of the same scope, in both commit orders, with the
// deletion admissions production composes.

type scopeDeletion struct {
	// pauseOn is a table the deletion transaction inserts into after it took its parent locks.
	pauseOn string
	// admit returns the Analysis Runs the deletion counted.
	admit func(t *testing.T, a analysisRig) func() (int64, error)
	// refusal is the answer to a deletion that finds a Run it cannot take along.
	refusal error
}

func scopeDeletions() map[string]scopeDeletion {
	return map[string]scopeDeletion{
		"Book": {
			pauseOn: "trading_analysis_book_deletion_worksets",
			admit: func(t *testing.T, a analysisRig) func() (int64, error) {
				bookdeletion.InstallAuthority(t, a.ctx, a.pool)
				a.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
				admit, err := bootstrap.NewBookDeletionAdmission(a.pool, a.runner)
				if err != nil {
					t.Fatal(err)
				}
				command := bookdelete.Command{
					OwnerID: strconv.FormatInt(owner, 10), BookID: strconv.FormatInt(a.book, 10), Key: "analysis-book",
				}
				return func() (int64, error) {
					receipt, err := admit(a.ctx, command, 1, deleteRequestID)
					return receipt.Affected.AnalysisRuns, err
				}
			},
		},
		"Account": {
			pauseOn: "trading_analysis_account_deletion_worksets",
			admit: func(t *testing.T, a analysisRig) func() (int64, error) {
				var account int64
				if err := a.pool.QueryRow(a.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, a.book).
					Scan(&account); err != nil {
					t.Fatal(err)
				}
				admit, err := bootstrap.NewAccountDeletionAdmission(a.pool, a.runner, lockFixtureMember(a.resultRig))
				if err != nil {
					t.Fatal(err)
				}
				command := accountdelete.Command{OwnerID: owner, AccountID: account, Key: "analysis-account"}
				return func() (int64, error) {
					receipt, err := admit(a.ctx, command, 1, deleteRequestID-1)
					return receipt.Affected.AnalysisRuns, err
				}
			},
		},
		"Session": {
			pauseOn: "trading_analysis_session_deletion_worksets",
			// Session deletion cannot yet tell which Runs use its Revisions, so any Run of the Book stops it.
			refusal: sessiondelete.ErrUnavailable,
			admit: func(t *testing.T, a analysisRig) func() (int64, error) {
				admit, err := bootstrap.NewSessionDeletionAdmission(a.pool, a.runner, lockFixtureMember(a.resultRig),
					func(context.Context) (int64, error) { return deleteRequestID - 2, nil })
				if err != nil {
					t.Fatal(err)
				}
				command := sessiondelete.Command{OwnerID: owner, SessionID: a.session, Key: "analysis-session"}
				return func() (int64, error) {
					_, err := admit(a.ctx, command, 1)
					return 0, err
				}
			},
		},
	}
}

func newAnalysisDeletionRig(t *testing.T) analysisRig {
	t.Helper()
	r, revision := publishedForAnalysis(t)
	r.installDeletion(t)
	r.installMigrations(t, "analysis/0004_run_admission.sql")
	return openAnalysis(t, r, revision)
}

// pauseAfterInsert makes the next insert into the table wait until the returned function is called.
func (a analysisRig) pauseAfterInsert(t *testing.T, table string) (int32, func()) {
	t.Helper()
	a.ddl(t, `CREATE FUNCTION hold_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(TG_RELID::bigint);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_insert AFTER INSERT ON `+table+` FOR EACH ROW EXECUTE FUNCTION hold_insert();`)
	barrier, holder := a.heldBy(t, `SELECT pg_advisory_xact_lock($1::regclass::oid::bigint)`, table)

	return holder, func() {
		if err := barrier.Commit(a.ctx); err != nil {
			t.Fatal(err)
		}
	}
}

type erased struct {
	runs int64
	err  error
}

func start(erase func() (int64, error)) <-chan erased {
	done := make(chan erased, 1)
	go func() {
		runs, err := erase()
		done <- erased{runs, err}
	}()
	return done
}

func (a analysisRig) mustHaveCounted(t *testing.T, scope scopeDeletion, got erased) {
	t.Helper()
	if scope.refusal != nil {
		if !errors.Is(got.err, scope.refusal) ||
			a.count(t, `SELECT count(*) FROM trading_deletion_requests`) != 0 {
			t.Fatalf("deletion with a Run: %+v", got)
		}
		return
	}
	if got.err != nil || got.runs != 1 {
		t.Fatalf("deletion did not count the committed Run: %+v", got)
	}
}

func TestAnalysisAdmissionAndDeletionSerialize(t *testing.T) {
	for name, scope := range scopeDeletions() {
		t.Run(name+"/admission commits first", func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scope.admit(t, a)
			run := a.mustAdmit(t, a.command("key"))

			a.mustHaveCounted(t, scope, <-start(erase))
			if scope.refusal == nil {
				a.mustRefuse(t, a.command("key"), analysis.ErrDeleted)
				a.mustRefuse(t, a.command("late"), analysis.ErrDeleted)
			} else if got := a.mustAdmit(t, a.command("key")); got.ID != run.ID {
				t.Fatalf("%+v", got)
			}
			a.mustStore(t, 1, 1)
		})

		t.Run(name+"/deletion commits first", func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scope.admit(t, a)
			if got := <-start(erase); got.err != nil || got.runs != 0 {
				t.Fatalf("%+v", got)
			}
			a.mustRefuse(t, a.command("key"), analysis.ErrDeleted)
			a.mustStore(t, 0, 0)
		})

		t.Run(name+"/deletion waits for admission", func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scope.admit(t, a)
			holder, release := a.pauseAfterInsert(t, "trading_analysis_dispatches")
			admission := a.start(a.command("key"))
			a.mustQueue(t, holder, 1)
			deletion := start(erase)
			a.mustQueue(t, holder, 2)
			release()

			if got := <-admission; got.err != nil {
				t.Fatal("admission holding the locks:", got.err)
			}
			a.mustHaveCounted(t, scope, <-deletion)
			a.mustStore(t, 1, 1)
		})

		t.Run(name+"/admission waits for deletion", func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scope.admit(t, a)
			holder, release := a.pauseAfterInsert(t, scope.pauseOn)
			deletion := start(erase)
			a.mustQueue(t, holder, 1)
			admission := a.start(a.command("key"))
			a.mustQueue(t, holder, 2)
			release()

			if got := <-deletion; got.err != nil || got.runs != 0 {
				t.Fatalf("deletion holding the locks: %+v", got)
			}
			if got := <-admission; !errors.Is(got.err, analysis.ErrDeleted) {
				t.Fatalf("admission after the deletion: %+v", got)
			}
			a.mustStore(t, 0, 0)
		})
	}
}
