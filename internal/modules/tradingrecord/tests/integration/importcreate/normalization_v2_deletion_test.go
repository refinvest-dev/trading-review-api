package importcreate_test

import (
	"context"
	stdmaps "maps"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const (
	otherBookID    int64 = 9223372036854775800
	otherAccountID int64 = 9223372036854775801
)

// installDeletion adds what the deletion participants and Workers read to the publication harness.
func (r resultRig) installDeletion(t *testing.T) {
	t.Helper()
	const migrations = "../../../../../../migrations/"
	const inventory = "../../../../../../engineering/sql/book-deletion-inventory/"
	r.ddl(t, `ALTER TABLE trading_source_artifacts ADD COLUMN IF NOT EXISTS deletion_failure text`)
	bookdeletion.InstallRequests(t, r.ctx, r.pool)
	bookdeletion.InstallWorksetsOverRuns(t, r.ctx, r.pool, migrations+"tradingrecord/0002_book_deletion_parents.sql")
	for _, path := range []string{
		migrations + "tradingrecord/0001_raw_upload_candidates.sql",
		migrations + "tradingrecord/0008_raw_artifact_deletion_details.sql",
		migrations + "tradingrecord/0009_raw_deletion_normalization_inventory.sql",
		migrations + "tradingrecord/0011_run_identity_guard.sql", inventory + "reprocessing.sql",
		migrations + "analysis/0003_run_identities_book_deletion_inventory.sql",
		migrations + "analysis/0002_session_deletion_inventory.sql",
		migrations + "tradingrecord/0004_account_deletion_worksets.sql",
		migrations + "tradingrecord/0005_account_book_dependency_proofs.sql",
		migrations + "tradingrecord/0006_account_internal_book_primary.sql",
		migrations + "tradingrecord/0007_account_deletion_retained_book_scope.sql",
		migrations + "analysis/0001_account_deletion_inventory.sql",
		migrations + "analysis/0004_run_admission.sql",
		migrations + "analysis/0005_run_deletion.sql",
		migrations + "analysis/0007_input_artifacts.sql",
		migrations + "analysis/0008_input_grants.sql",
		migrations + "analysis/0009_dispatch_submission.sql",
		migrations + "analysis/0010_run_runtime_deletion.sql",
		migrations + "analysis/0011_run_polling.sql",
		migrations + "analysis/0012_result_storage.sql",
		migrations + "analysis/0015_result_pairs.sql",
	} {
		ddl, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		r.ddl(t, string(ddl))
	}
}

// publishInAnotherBook publishes a third V2 Session that a deletion of the first Book must not touch.
func (r resultRig) publishInAnotherBook(t *testing.T, account int64) int64 {
	t.Helper()
	if account == otherAccountID {
		r.exec(t, `INSERT INTO trading_accounts
SELECT (jsonb_populate_record(a,jsonb_build_object('id',$1::bigint))).* FROM trading_accounts a WHERE a.owner_member_id=$2`,
			account, owner)
		r.exec(t, `INSERT INTO trading_account_controls(account_id,owner_member_id) VALUES ($1,$2)
ON CONFLICT DO NOTHING`, account, owner)
	}
	r.exec(t, `INSERT INTO trading_books
SELECT (jsonb_populate_record(b,jsonb_build_object('id',$1::bigint,'account_id',$2::bigint,
  'latest_ledger_revision_id',NULL))).* FROM trading_books b WHERE b.id=$3`, otherBookID, account, r.book)
	session := r.addSession(t, otherBookID, 3, documentOf(t, overlapV2Path, "overlapping"))
	r.mustReceive(t, true)
	r.mustBeAccepted(t, session)
	return session
}

func lockFixtureMember(r resultRig) func(context.Context, *database.Scope, int64, int64) error {
	return func(ctx context.Context, scope *database.Scope, member, revision int64) error {
		var allowed bool
		return scope.Scan(ctx, r.pool,
			`SELECT allowed AND revision=$2 FROM auth_member_access WHERE member_id=$1 FOR SHARE`,
			[]any{member, revision}, &allowed)
	}
}

// Every external copy is reported absent. Removing files and Compute jobs is covered by the Worker tests.
func everythingAbsent() deletion.CleanupEffects {
	return deletion.CleanupEffects{
		Normalization: func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
			return bookdelete.NormalizationResult{VerifiedAbsentAt: time.Now()}, nil
		},
		AnalysisRuntime: func(context.Context, bookdelete.AnalysisRuntimeDeletion) (bookdelete.AnalysisRuntimeResult, error) {
			return bookdelete.AnalysisRuntimeResult{VerifiedAbsentAt: time.Now()}, nil
		},
		RunCopy:     func(context.Context, string) (bookdelete.CopyResult, error) { return bookdelete.CopyAbsent, nil },
		SessionCopy: func(context.Context, int64) (bookdelete.CopyResult, error) { return bookdelete.CopyAbsent, nil },
		ArtifactCopy: func(context.Context, bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
			return bookdelete.CopyAbsent, nil
		},
		LegacyCopy: func(context.Context, bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
			return bookdelete.CopyAbsent, nil
		},
		RawObject: func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
			return bookdelete.CopyAbsent, nil
		},
	}
}

// drive ticks a real deletion cycle until its request completes.
func (r resultRig) drive(t *testing.T, request int64, tick func(context.Context, time.Duration) error) {
	t.Helper()
	var state, failure string
	for range 80 {
		if err := tick(r.ctx, time.Minute); err != nil {
			t.Fatal("tick:", state, err)
		}
		if err := r.pool.QueryRow(r.ctx, `SELECT state,COALESCE(failure_code,'') FROM trading_deletion_requests
WHERE id=$1`, request).Scan(&state, &failure); err != nil {
			t.Fatal(err)
		}
		if state == "COMPLETED" {
			return
		}
	}
	var done string
	_ = r.pool.QueryRow(r.ctx, `SELECT COALESCE(string_agg(component,',' ORDER BY component),'')
FROM trading_deletion_checkpoints WHERE request_id=$1`, request).Scan(&done)
	t.Fatalf("deletion stopped at %s %s after %s", state, failure, done)
}

func (r resultRig) deleteBook(t *testing.T) {
	t.Helper()
	const id = deleteRequestID
	bookdeletion.InstallAuthority(t, r.ctx, r.pool)
	r.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
	admit, err := bootstrap.NewBookDeletionAdmission(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	command := bookdelete.Command{OwnerID: strconv.FormatInt(owner, 10), BookID: strconv.FormatInt(r.book, 10), Key: "v2-book"}
	if _, err := admit(r.ctx, command, 1, id); err != nil {
		t.Fatal("admit Book deletion:", err)
	}
	worker, err := bootstrap.NewBookDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	r.drive(t, id, deletion.NewBookCycle(worker, everythingAbsent()).Tick)
}

func (r resultRig) deleteAccount(t *testing.T) {
	t.Helper()
	const id = deleteRequestID - 1
	var account int64
	if err := r.pool.QueryRow(r.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, r.book).Scan(&account); err != nil {
		t.Fatal(err)
	}
	admit, err := bootstrap.NewAccountDeletionAdmission(r.pool, r.runner, lockFixtureMember(r))
	if err != nil {
		t.Fatal(err)
	}
	command := accountdelete.Command{OwnerID: owner, AccountID: account, Key: "v2-account"}
	if _, err := admit(r.ctx, command, 1, id); err != nil {
		t.Fatal("admit Account deletion:", err)
	}
	worker, err := bootstrap.NewAccountDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	r.drive(t, id, deletion.NewAccountCycle(worker, everythingAbsent()).Tick)
}

func (r resultRig) deleteSession(t *testing.T, session int64) {
	t.Helper()
	const id = deleteRequestID - 2
	admit, err := bootstrap.NewSessionDeletionAdmission(r.pool, r.runner, lockFixtureMember(r),
		func(context.Context) (int64, error) { return id, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admit(r.ctx, sessiondelete.Command{OwnerID: owner, SessionID: session, Key: "v2-session"}, 1); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
	worker, err := bootstrap.NewSessionDeletionWorker(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	r.drive(t, id, deletion.NewBookCycle(worker, everythingAbsent()).Tick)
}

// deleteOriginal removes one uploaded file of a Session and keeps everything derived from it.
func (r resultRig) deleteOriginal(t *testing.T, session int64) {
	t.Helper()
	const id = deleteRequestID - 3
	var artifact int64
	if err := r.pool.QueryRow(r.ctx, `SELECT min(id) FROM trading_source_artifacts WHERE import_session_id=$1`,
		session).Scan(&artifact); err != nil {
		t.Fatal(err)
	}
	admit, err := recorddeletion.NewRawArtifact(r.pool, r.runner, lockFixtureMember(r))
	if err != nil {
		t.Fatal(err)
	}
	command := artifactdelete.Command{OwnerID: owner, ArtifactID: artifact, Key: "v2-original"}
	if _, err := admit(r.ctx, command, 1, id); err != nil {
		t.Fatal("admit Raw-only deletion:", err)
	}
	execute, err := recorddeletion.NewRawArtifactExecution(r.pool, r.runner)
	if err != nil {
		t.Fatal(err)
	}
	r.drive(t, id, rawCycleWithoutExternalCopies(execute).Tick)
}

func rawCycleWithoutExternalCopies(execute artifactdelete.Execution) *deletion.RawArtifactCycle {
	normalize := func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.NormalizationProgress, error) {
		plan, err := execute.PlanNormalization(ctx, lease)
		if err != nil {
			return artifactdelete.NormalizationProgress{}, err
		}
		if plan.Target != nil {
			receipt := artifactdelete.NormalizationReceipt{Target: *plan.Target, VerifiedAbsentAt: time.Now()}
			return artifactdelete.NormalizationProgress{Receipt: &receipt}, execute.FinishNormalization(ctx, lease, receipt)
		}
		checkpoint, err := execute.VerifyComputeRuntime(ctx, lease)
		return artifactdelete.NormalizationProgress{Checkpoint: checkpoint}, err
	}
	copies := func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.CopyProgress, error) {
		plan, err := execute.PlanCopy(ctx, lease)
		if err != nil {
			return artifactdelete.CopyProgress{}, err
		}
		if plan.Target != nil {
			return artifactdelete.CopyProgress{Copy: plan.Target},
				execute.FinishCopy(ctx, lease, *plan.Target, artifactdelete.CopyAbsent)
		}
		checkpoint, err := execute.VerifyTemporaryCopies(ctx, lease)
		return artifactdelete.CopyProgress{Checkpoint: checkpoint}, err
	}
	objects := func(ctx context.Context, lease artifactdelete.Lease) (artifactdelete.RawObjectProgress, error) {
		plan, err := execute.PlanRawObject(ctx, lease)
		if err != nil {
			return artifactdelete.RawObjectProgress{}, err
		}
		if plan.Target != nil {
			return artifactdelete.RawObjectProgress{Object: plan.Target},
				execute.FinishRawObject(ctx, lease, *plan.Target, artifactdelete.CopyAbsent)
		}
		checkpoint, err := execute.VerifyRawObjects(ctx, lease)
		return artifactdelete.RawObjectProgress{Checkpoint: checkpoint}, err
	}
	return deletion.NewRawArtifactCycle(execute, normalize, copies, objects)
}

// NV2-A14: deleting a Book, an Account or a Session takes exactly its own supplement rows. Deleting an original
// file keeps them all. The data is what Go admitted and published, and the deletion runs its real admission and
// cycle; only the external copies are stubbed.
func TestResultV2SupplementFollowsItsDeletion(t *testing.T) {
	for name, tc := range map[string]struct {
		// third is the Account of an extra Book published before the deletion, or zero for none.
		third  int64
		erase  func(resultRig, *testing.T, int64)
		erased []int // indexes into first, second, third Session
	}{
		"Session":            {0, func(r resultRig, t *testing.T, second int64) { r.deleteSession(t, second) }, []int{1}},
		"Book":               {9223372036854775806, func(r resultRig, t *testing.T, _ int64) { r.deleteBook(t) }, []int{0, 1}},
		"Account":            {otherAccountID, func(r resultRig, t *testing.T, _ int64) { r.deleteAccount(t) }, []int{0, 1}},
		"original file only": {0, func(r resultRig, t *testing.T, second int64) { r.deleteOriginal(t, second) }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, second := publishTwoSessionsV2(t)
			r.installDeletion(t)
			sessions := []int64{r.session, second}
			if tc.third != 0 {
				sessions = append(sessions, r.publishInAnotherBook(t, tc.third))
			}

			before := r.supplements(t)
			if len(before) != len(sessions) {
				t.Fatal("supplement rows before deletion", len(before))
			}
			want := stdmaps.Clone(before)
			for _, index := range tc.erased {
				delete(want, r.revisionOf(t, sessions[index]))
			}

			tc.erase(r, t, second)

			if got := r.supplements(t); !stdmaps.Equal(got, want) {
				t.Fatalf("supplement rows of %d Revisions remain, want %d", len(got), len(want))
			}
			// The kept Revisions are still whole.
			if n := r.count(t, `SELECT count(*) FROM trading_ledger_revisions`); n != len(want) {
				t.Fatal("revisions", n, len(want))
			}
		})
	}
}
