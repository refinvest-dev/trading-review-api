package bookdeletion_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

const expireRaw = `
UPDATE trading_source_artifacts SET retention_status='DELETED',object_key=NULL,wrapped_dek=NULL,key_version=NULL,
    filename=NULL,deleted_at=now()-interval '1 day' WHERE id=201`

// expiredRaw is an Account with one Book whose Artifact 201 was already cleaned
// by retention. Artifact 203 of the same Session still has its original.
func expiredRaw(t *testing.T) fixture {
	t.Helper()

	f := setupRawUnderBook(t)
	f.installAccountAdmission(t)
	f.withKeyColumns(t)
	f.exec(t, expireRaw)

	return f
}

// parentAdmissions runs a case against both deletions that capture the Artifact.
func parentAdmissions(t *testing.T, run func(t *testing.T, admit func(fixture), request int64)) {
	t.Helper()

	t.Run("Book", func(t *testing.T) {
		run(t, func(f fixture) { f.admitBookAfterRaw(t) }, requestID)
	})
	t.Run("Account", func(t *testing.T) {
		run(t, func(f fixture) { f.admitAccountForWorker(t) }, accountRequestID)
	})
}

func TestBookCompletesAfterRetentionRemovedAnOriginal(t *testing.T) {
	f := expiredRaw(t)
	f.admitBookAfterRaw(t)
	f.withBookPrimaryData(t)

	f.assertBookStage(t, stageCompleted)
}

func TestAccountCompletesAfterRetentionRemovedAnOriginal(t *testing.T) {
	f := expiredRaw(t)

	f.assertAccountStage(t, stageAccountDone)
}

func TestParentAdmissionVerifiesOnlyARetentionRemovedOriginal(t *testing.T) {
	parentAdmissions(t, func(t *testing.T, admit func(fixture), request int64) {
		f := expiredRaw(t)
		admit(f)

		f.assertRawCondition(t, `
SELECT bool_and(CASE t.artifact_id WHEN 201 THEN t.object_key IS NULL AND t.verified_at IS NOT DISTINCT FROM r.requested_at
                                   ELSE t.object_key IS NOT DISTINCT FROM 'sibling-raw' AND t.verified_at IS NULL END) AND count(*)=2
FROM trading_deletion_object_tasks t JOIN trading_deletion_requests r ON r.id=t.request_id WHERE r.id=$1`, request)
	})
}

func TestParentAdmissionKeepsAnUnexplainedMissingLocatorUnverified(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"not deleted", "retention_status='DELETION_FAILED'"},
		{"wrapped key left", `wrapped_dek='\x01'`},
		{"key version left", "key_version='k1'"},
		{"no deletion time", "deleted_at=NULL"},
		{"infinite deletion time", "deleted_at='-infinity'"},
		{"future deletion time", "deleted_at=now()+interval '1 hour'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parentAdmissions(t, func(t *testing.T, admit func(fixture), request int64) {
				f := expiredRaw(t)
				f.exec(t, "UPDATE trading_source_artifacts SET "+tc.change+" WHERE id=201")
				admit(f)

				f.requireUnverifiedRaw(t, request)
			})
		})
	}
}

func TestParentStaysPendingOnAnUnexplainedMissingLocator(t *testing.T) {
	const loseDeletionTime = "UPDATE trading_source_artifacts SET deleted_at=NULL WHERE id=201"

	t.Run("Book", func(t *testing.T) {
		f := expiredRaw(t)
		f.exec(t, loseDeletionTime)
		f.admitBookAfterRaw(t)
		f.withBookPrimaryData(t)

		f.assertBookStage(t, stageStorage)
	})
	t.Run("Account", func(t *testing.T) {
		f := expiredRaw(t)
		f.exec(t, loseDeletionTime)

		f.assertAccountStage(t, stageAccountStorage)
	})
}

// The Core cleanup also picks up the DELETION_PENDING row of a Raw-only request,
// so the row can be DELETED while that request still has work to prove.
func TestParentWaitsForAnUnfinishedRawArtifactRequestOnADeletedRow(t *testing.T) {
	prepare := func(t *testing.T) fixture {
		f := setupRawUnderBook(t)
		f.installAccountAdmission(t)
		f.withKeyColumns(t)
		f.admitRawForExecution(t)
		f.exec(t, expireRaw)

		return f
	}

	t.Run("Book", func(t *testing.T) {
		f := prepare(t)
		f.admitBookAfterRaw(t)
		f.requireUnverifiedRaw(t, requestID)
		f.withBookPrimaryData(t)

		f.assertBookStage(t, stageRuntime)
	})
	t.Run("Account", func(t *testing.T) {
		f := prepare(t)

		f.assertAccountStage(t, stageAccountRuntime)
		f.requireUnverifiedRaw(t, accountRequestID)
	})
}

// A verified Object task is not enough: the slot inspection behind
// TEMPORARY_COPIES must be recorded before the raw proofs can be.
func TestVerifiedRawTasksDoNotReplaceTheTemporaryCopyProof(t *testing.T) {
	const bothExpired = `
UPDATE trading_source_artifacts SET retention_status='DELETED',object_key=NULL,deleted_at=now()-interval '1 day' WHERE id=203`
	const missingSlot = `
UPDATE trading_deletion_copy_tasks SET verified_at=NULL WHERE request_id=$1 AND scope_type='RAW_SLOT' AND artifact_role='TRADE_HISTORY'`

	t.Run("Book", func(t *testing.T) {
		f := expiredRaw(t)
		f.exec(t, bothExpired)
		f.admitBookAfterRaw(t)
		f.withBookPrimaryData(t)
		worker, lease := claimRuntimePlan(t, f)
		seedTemporaryCopyProofs(t, f)
		f.exec(t, missingSlot, requestID)
		if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
			t.Fatalf("record Compute proof: %v, %v", result, err)
		}
		lease = reclaimCancellation(t, f, worker)
		if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
			t.Fatalf("missing slot proof was accepted: %v, %v", result, err)
		}
		f.requireVerifiedRawWithoutCheckpoint(t, requestID)

		seedTemporaryCopyProofs(t, f)
		if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
			t.Fatalf("record copy proof: %v, %v", result, err)
		}
		started, err := worker.BeginPrimaryPurge(f.context, reclaimCancellation(t, f, worker))
		if err != nil || started == nil {
			t.Fatalf("enter primary purge: %v, %v", started != nil, err)
		}
		if result, err := worker.PurgePrimary(f.context, *started); result != bookdelete.PrimaryPurgeRecorded || err != nil {
			t.Fatalf("primary purge: %v, %v", result, err)
		}
		next, err := worker.Claim(f.context, testLease)
		if err != nil || next == nil {
			t.Fatalf("claim after primary purge: %v", err)
		}
		raw, err := worker.BeginObjectPurge(f.context, *next)
		if err != nil || raw == nil {
			t.Fatalf("enter object purge: %v, %v", raw != nil, err)
		}

		f.requireCopyCheckpointForRaw(t, requestID, func() (bookdelete.RawStorageResult, error) {
			return worker.VerifyRawStorage(f.context, *raw)
		})
	})
	t.Run("Account", func(t *testing.T) {
		f := expiredRaw(t)
		f.exec(t, bothExpired)
		f.withBookPrimaryData(t)
		worker, lease := startAccountNormalization(t, f)
		f.seedAccountItemProofs(t)
		f.exec(t, missingSlot, accountRequestID)
		if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
			t.Fatalf("record Compute proof: %v, %v", result, err)
		}
		lease = f.claimAccount(t, worker)
		assertAccountCopiesPending(t, f, worker, lease)
		f.requireVerifiedRawWithoutCheckpoint(t, accountRequestID)

		f.seedAccountItemProofs(t)
		if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
			t.Fatalf("record copy proof: %v, %v", result, err)
		}
		lease = requireAccountPrimaryEntry(t, f, worker, f.claimAccount(t, worker))
		if result, err := worker.PurgeInternalBookPrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
			t.Fatalf("internal Book primary purge: %v, %v", result, err)
		}

		lease = f.claimAccount(t, worker)
		f.requireCopyCheckpointForRaw(t, accountRequestID, func() (bookdelete.RawStorageResult, error) {
			return worker.VerifyInternalRawStorage(f.context, lease)
		})
	})
}

// Retention looks only in its own storage root. The slot directory is derived
// from the Session and role, so an original it missed is still found without a locator.
func TestParentFindsAnOriginalThatRetentionMissed(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	original := "objects/" + artifactCopyHash("RAW:101:TRADE_HISTORY") + "/" + rawCopyObjectID

	for _, root := range []string{"Core", "Go"} {
		prepare := func(t *testing.T) (string, bookdelete.PurgeArtifactCopy) {
			core, native := prepareRawDeleteRoots(t, false)
			leftover := filepath.Join(core, original)
			if root == "Go" {
				leftover = filepath.Join(native, original)
			}
			writeSessionCopyFile(t, leftover, "fixture")
			purge, closeFiles, err := recorddeletion.PrepareArtifactCopyPurge(core, native, sessionCopyStorageID)
			if err != nil {
				t.Fatal("prepare artifact copy purge:", err)
			}
			t.Cleanup(closeFiles)

			return leftover, purge
		}

		t.Run("Book/"+root, func(t *testing.T) {
			f := setupRunInventory(t)
			f.installRunInventory(t, "reprocessing.sql")
			f.installRunInventory(t, "analysis.sql")
			addSessionCopyJournal(t, f)
			f.exec(t, expireRaw)
			f.admitBookAfterRaw(t)
			leftover, purge := prepare(t)
			worker, lease := claimRuntimePlan(t, f)
			markSessionCopyVerified(t, f)

			if result, err := worker.ProcessArtifactCopy(f.context, lease, purge); result != bookdelete.CopyPending || err != nil {
				t.Fatalf("leftover original was not detected: %v, %v", result, err)
			}
			requireCopyFile(t, leftover)
			if err := os.Remove(leftover); err != nil {
				t.Fatal(err)
			}
			if result, err := worker.ProcessArtifactCopy(f.context, nextSessionCopyClaim(t, f, worker), purge); result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("empty slot was not accepted: %v, %v", result, err)
			}
		})
		t.Run("Account/"+root, func(t *testing.T) {
			f := accountCopyFixture(t)
			f.exec(t, expireRaw)
			leftover, purge := prepare(t)
			worker, _ := startAccountNormalization(t, f)
			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, accountRequestID)
			f.seedAccountItemProofs(t)
			f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=NULL WHERE request_id=$1 AND scope_type='RAW_SLOT'`, accountRequestID)
			effects := unexpectedBookCopies(t)
			effects.Artifact = purge
			process := func() (bookdelete.CopyResult, error) {
				f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, accountRequestID)
				return worker.ProcessInternalBookCopy(f.context, f.claimAccount(t, worker), accountdelete.InternalBook{ID: internalBookID}, effects)
			}

			if result, err := process(); result != bookdelete.CopyPending || err != nil {
				t.Fatalf("leftover original was not detected: %v, %v", result, err)
			}
			requireCopyFile(t, leftover)
			if err := os.Remove(leftover); err != nil {
				t.Fatal(err)
			}
			if result, err := process(); result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("empty slot was not accepted: %v, %v", result, err)
			}
		})
	}
}

// A null locator can only carry the admission proof. A later time would mean
// that some step claimed to verify an object it could not name.
func TestAccountRejectsALaterProofWithoutALocator(t *testing.T) {
	f, worker, lease := prepareAccountRawStorage(t, nil)
	f.exec(t, `
UPDATE trading_deletion_object_tasks t SET verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND t.request_id=r.id`, accountRequestID)

	result, err := worker.VerifyInternalRawStorage(f.context, lease)
	if result != bookdelete.RawStoragePending || err == nil {
		t.Fatalf("unnamed object proof was accepted: %v, %v", result, err)
	}
	f.requireNoAccountRawCheckpoints(t)
}

func (f fixture) requireUnverifiedRaw(t *testing.T, request int64) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT object_key IS NULL AND verified_at IS NULL FROM trading_deletion_object_tasks WHERE request_id=$1 AND artifact_id=201`, request)
}

func (f fixture) requireVerifiedRawWithoutCheckpoint(t *testing.T, request int64) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT (SELECT count(*)=2 AND bool_and(verified_at IS NOT NULL) FROM trading_deletion_object_tasks WHERE request_id=$1)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1
                   AND component IN ('TEMPORARY_COPIES','RAW_OBJECTS','RAW_KEYS'))`, request)
}

// requireCopyCheckpointForRaw removes only the TEMPORARY_COPIES checkpoint of a
// request that is otherwise ready, so nothing else can explain the refusal.
func (f fixture) requireCopyCheckpointForRaw(t *testing.T, request int64, verify func() (bookdelete.RawStorageResult, error)) {
	t.Helper()
	var at time.Time
	if err := f.db.Pool.QueryRow(f.context, `
DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='TEMPORARY_COPIES' RETURNING verified_at`, request).Scan(&at); err != nil {
		t.Fatal("remove copy checkpoint:", err)
	}
	if result, err := verify(); result != bookdelete.RawStoragePending || err == nil {
		t.Fatalf("raw storage ignored the missing copy checkpoint: %v, %v", result, err)
	}
	f.requireVerifiedRawWithoutCheckpoint(t, request)

	f.exec(t, `INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,'TEMPORARY_COPIES',$2)`, request, at)
	if result, err := verify(); result != bookdelete.RawStorageRecorded || err != nil {
		t.Fatalf("raw storage was refused with the copy checkpoint: %v, %v", result, err)
	}
}

// seedAccountItemProofs stands in for the per-item Compute and copy steps.
func (f fixture) seedAccountItemProofs(t *testing.T) {
	t.Helper()
	for _, table := range []string{"trading_deletion_copy_tasks", "trading_deletion_revision_tasks", "trading_deletion_runtime_tasks"} {
		f.exec(t, "UPDATE "+table+" t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=t.request_id", accountRequestID)
	}
	f.exec(t, `
UPDATE trading_deletion_worksets w SET legacy_copies_verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=w.request_id`, accountRequestID)
}
