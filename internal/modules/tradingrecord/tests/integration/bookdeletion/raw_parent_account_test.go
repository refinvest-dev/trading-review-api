package bookdeletion_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// rawUnderBlockedAccount admits the Raw-only request first and then the Account
// that owns the Book of that Artifact.
func rawUnderBlockedAccount(t *testing.T) fixture {
	t.Helper()

	f := setupRawUnderBook(t)
	f.installAccountAdmission(t)
	f.withKeyColumns(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)

	return f
}

const (
	stageAccountRuntime bookStage = "Account waiting for COMPUTE_RUNTIME"
	stageAccountCopies  bookStage = "Account waiting for TEMPORARY_COPIES"
	stageAccountStorage bookStage = "Account waiting for RAW storage"
	stageAccountDone    bookStage = "Account completed"
)

// driveAccount runs the Account request through its real steps to completion.
// The per-item proofs are seeded because their own evidence is
// verified by the Account tests; the Raw-only dependency is not seeded.
func driveAccount(t *testing.T, f fixture) bookStage {
	t.Helper()

	f.withBookPrimaryData(t)
	worker, lease := startAccountNormalization(t, f)
	for _, table := range []string{"trading_deletion_copy_tasks", "trading_deletion_revision_tasks", "trading_deletion_runtime_tasks"} {
		f.exec(t, "UPDATE "+table+" t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=t.request_id", accountRequestID)
	}
	f.exec(t, `
UPDATE trading_deletion_worksets w SET legacy_copies_verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=w.request_id`, accountRequestID)

	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if err != nil {
		t.Fatal("verify Account runtime:", err)
	}
	if result != bookdelete.ComputeRuntimeRecorded {
		return stageAccountRuntime
	}

	copies, err := worker.VerifyTemporaryCopies(f.context, f.claimAccount(t, worker))
	if err != nil {
		t.Fatal("verify Account temporary copies:", err)
	}
	if copies != bookdelete.TemporaryCopiesRecorded {
		return stageAccountCopies
	}

	return finishAccount(t, f, worker)
}

// finishAccount purges the internal Book of the Artifact, removes its captured
// Objects and completes the Account request.
func finishAccount(t *testing.T, f fixture, worker *deletion.AccountWorker) bookStage {
	t.Helper()

	lease := requireAccountPrimaryEntry(t, f, worker, f.claimAccount(t, worker))
	if purged, err := worker.PurgeInternalBookPrimary(f.context, lease); purged != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("internal Book primary purge: %v, %v", purged, err)
	}

	lease = f.claimAccount(t, worker)
	for range 4 {
		result, err := worker.ProcessInternalRawObject(f.context, lease, absentRawObject)
		if err != nil {
			t.Fatal("process internal Raw object:", err)
		}
		if result == bookdelete.CopyNoWork {
			break
		}
		lease = f.claimAccount(t, worker)
	}

	recorded, err := worker.VerifyInternalRawStorage(f.context, lease)
	if err != nil {
		t.Fatal("verify internal Raw storage:", err)
	}
	if recorded != bookdelete.RawStorageRecorded {
		return stageAccountStorage
	}

	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyInternalDerivedResults(f.context, lease); result != accountdelete.DerivedRecorded || err != nil {
		t.Fatalf("internal derived results: %v, %v", result, err)
	}
	lease = purgeAccountForCompletion(t, f, worker, f.claimAccount(t, worker))
	lease = enterAccountObjectPurge(t, f, worker, lease)
	if done, err := worker.Complete(f.context, lease); !done || err != nil {
		t.Fatalf("complete Account deletion: %v, %v", done, err)
	}
	f.assertRawCondition(t, `
SELECT state='COMPLETED' AND completed_at IS NOT NULL FROM trading_deletion_requests WHERE id=$1`, accountRequestID)

	return stageAccountDone
}

func (f fixture) assertAccountStage(t *testing.T, want bookStage) {
	t.Helper()

	if got := driveAccount(t, f); got != want {
		t.Fatalf("Account stopped at %q, want %q", got, want)
	}
}

func TestAccountWaitsForARawArtifactRequestThatIsNotComplete(t *testing.T) {
	t.Run("requested", func(t *testing.T) {
		f := rawUnderBlockedAccount(t)

		f.assertAccountStage(t, stageAccountRuntime)
	})
	t.Run("copies proven", func(t *testing.T) {
		f := rawUnderBlockedAccount(t)
		f.proveAfterAdmission(t, f.rawExecution(t))

		f.assertAccountStage(t, stageAccountRuntime)
	})
}

func TestAccountFollowsACompletedRawArtifactRequest(t *testing.T) {
	t.Run("completed after the Account was blocked", func(t *testing.T) {
		f := rawUnderBlockedAccount(t)
		f.admitAccountForWorker(t)
		f.completeRaw(t)

		f.assertAccountStage(t, stageAccountDone)
	})
	t.Run("completed before the Account was blocked", func(t *testing.T) {
		f := rawUnderBlockedAccount(t)
		f.completeRaw(t)

		f.assertAccountStage(t, stageAccountDone)
	})
}

func TestAccountNeedsACompleteRemediationOfAFailedRawArtifactRequest(t *testing.T) {
	for _, tc := range []struct {
		name        string
		state       string
		checkpoints int
		want        bookStage
	}{
		{"failed without remediation", "", 0, stageAccountRuntime},
		{"remediation still running", "PURGING_OBJECTS", 2, stageAccountRuntime},
		{"completed remediation without all components", "COMPLETED", 3, stageAccountRuntime},
		{"completed remediation", "COMPLETED", 4, stageAccountDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := rawUnderBlockedAccount(t)
			f.exec(t, failRaw, rawRequestID)
			if tc.state != "" {
				f.remediateRaw(t, tc.state, tc.checkpoints)
			}

			f.assertAccountStage(t, tc.want)
		})
	}
}

// An Account that depends on a Book already deleted on its own request relies on
// that Book's evidence, including a locator Raw-only had removed first.
func TestAccountFollowsAnIndependentBookThatOutlivedARawArtifactRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		book func(t *testing.T) fixture
	}{
		{"Raw-only completed after the Book was blocked", func(t *testing.T) fixture {
			f := rawUnderBlockedBook(t)
			f.completeRaw(t)

			return f
		}},
		{"Raw-only completed before the Book was blocked", func(t *testing.T) fixture {
			f := setupRawUnderBook(t)
			f.withKeyColumns(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
			f.admitRawForExecution(t)
			f.completeRaw(t)
			f.admitBookAfterRaw(t)
			f.withBookPrimaryData(t)

			return f
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.book(t)
			f.assertBookStage(t, stageCompleted)

			f.installAccountAdmission(t)
			f.admitAccountForWorker(t)
			worker := f.accountWorker(t)
			plan, err := worker.Plan(f.context, f.claimAccount(t, worker), 0, 1)
			if err != nil || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookProofRequired {
				t.Fatalf("plan completed Book dependency: %v", err)
			}
			if _, err := worker.VerifyBookDependency(f.context, plan.Lease, plan.Books[0].BookID); err != nil {
				t.Fatal("verify independent Book:", err)
			}

			lease := certifyAccountPrimaryDataInputs(t, f, worker, plan.Lease)
			lease = purgeAccountForCompletion(t, f, worker, lease)
			lease = enterAccountObjectPurge(t, f, worker, lease)
			if done, err := worker.Complete(f.context, lease); !done || err != nil {
				t.Fatalf("complete Account deletion: %v, %v", done, err)
			}
		})
	}
}
