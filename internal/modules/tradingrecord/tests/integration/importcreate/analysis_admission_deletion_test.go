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
	// request is the deletion request the admission creates.
	request int64
	// pauseOn is a table the deletion transaction inserts into after it took its parent locks.
	pauseOn string
	// admit returns the Analysis Runs the deletion counted.
	admit func(t *testing.T, a analysisRig) func() (int64, error)
}

func scopeDeletions() map[string]scopeDeletion {
	return map[string]scopeDeletion{
		"Book": {
			request: deleteRequestID,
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
			request: deleteRequestID - 1,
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
			request: deleteRequestID - 2,
			pauseOn: "trading_analysis_session_deletion_worksets",
			admit: func(t *testing.T, a analysisRig) func() (int64, error) {
				admit, err := bootstrap.NewSessionDeletionAdmission(a.pool, a.runner, lockFixtureMember(a.resultRig),
					func(context.Context) (int64, error) { return deleteRequestID - 2, nil })
				if err != nil {
					t.Fatal(err)
				}
				command := sessiondelete.Command{OwnerID: owner, SessionID: a.session, Key: "analysis-session"}
				return func() (int64, error) {
					receipt, err := admit(a.ctx, command, 1)
					return receipt.Affected.AnalysisRuns, err
				}
			},
		},
	}
}

func newAnalysisDeletionRig(t *testing.T) analysisRig {
	t.Helper()
	r, revision := publishedForAnalysis(t)
	r.installDeletion(t)
	return openAnalysis(t, r, revision)
}

// pauseAfterInsert makes the next insert into the table wait until the returned function is called.
func (a analysisRig) pauseAfterInsert(t *testing.T, table string) (int32, func()) {
	t.Helper()

	return a.pauseAfter(t, "INSERT", table)
}

// pauseAfter does the same for the named statement kind.
func (a analysisRig) pauseAfter(t *testing.T, event, table string) (int32, func()) {
	t.Helper()
	a.ddl(t, `CREATE FUNCTION hold_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(TG_RELID::bigint);
    RETURN NEW;
END $$;
CREATE TRIGGER hold_insert AFTER `+event+` ON `+table+` FOR EACH ROW EXECUTE FUNCTION hold_insert();`)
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

func (a analysisRig) mustHaveCounted(t *testing.T, got erased) {
	t.Helper()
	if got.err != nil || got.runs != 1 {
		t.Fatalf("deletion did not count the committed Run: %+v", got)
	}
}

func TestAnalysisAdmissionAndDeletionSerialize(t *testing.T) {
	for name, scope := range scopeDeletions() {
		t.Run(name+"/admission commits first", func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scope.admit(t, a)
			a.mustAdmit(t, a.command("key"))

			a.mustHaveCounted(t, <-start(erase))
			a.mustRefuse(t, a.command("key"), analysis.ErrDeleted)
			a.mustRefuse(t, a.command("late"), analysis.ErrDeleted)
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
			a.mustHaveCounted(t, <-deletion)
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
