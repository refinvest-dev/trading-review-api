package bookdeletion_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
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
	stageAccountCopied  bookStage = "Account TEMPORARY_COPIES recorded"
)

// driveAccount runs the Account request through its two cancellation
// checkpoints. The per-item proofs are seeded because their own evidence is
// verified by the Account tests; the Raw-only dependency is not seeded.
func driveAccount(t *testing.T, f fixture) bookStage {
	t.Helper()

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

	return stageAccountCopied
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

		f.assertAccountStage(t, stageAccountCopied)
	})
	t.Run("completed before the Account was blocked", func(t *testing.T) {
		f := rawUnderBlockedAccount(t)
		f.completeRaw(t)

		f.assertAccountStage(t, stageAccountCopied)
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
		{"completed remediation", "COMPLETED", 4, stageAccountCopied},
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
