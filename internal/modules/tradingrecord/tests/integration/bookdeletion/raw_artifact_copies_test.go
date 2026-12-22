package bookdeletion_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

// finishCopies drives every copy that the current claim may purge and returns
// the targets in the order they were offered. Each result releases the lease.
func (f fixture) finishCopies(t *testing.T, execute artifactdelete.Execution) []artifactdelete.CopyTarget {
	t.Helper()
	var offered []artifactdelete.CopyTarget
	for range 8 {
		lease := f.claimRaw(t, execute)
		plan, err := execute.PlanCopy(f.context, lease)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Target == nil {
			if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
			return offered
		}
		if err := execute.FinishCopy(f.context, lease, *plan.Target, artifactdelete.CopyAbsent); err != nil {
			t.Fatal(err)
		}
		offered = append(offered, *plan.Target)
	}
	t.Fatal("copy plan did not settle")

	return nil
}

// startReleased begins cancellation and returns the lease so later steps claim again.
func (f fixture) startReleased(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	lease := f.startRaw(t, execute)
	if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
}

func (f fixture) verifyRuntime(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	lease := f.claimRaw(t, execute)
	plan, err := execute.PlanNormalization(f.context, lease)
	if err != nil || plan.Target == nil {
		t.Fatalf("expected a Run target: %v", err)
	}
	if err := execute.FinishNormalization(f.context, lease, artifactdelete.NormalizationReceipt{
		Target: *plan.Target, VerifiedAbsentAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	lease = f.claimRaw(t, execute)
	if result, err := execute.VerifyComputeRuntime(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("runtime checkpoint: %v, %v", result, err)
	}
}

func TestRawArtifactCopiesWaitForTheirProofsAndRecordTheCheckpoint(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)

	offered := f.finishCopies(t, execute)
	if len(offered) != 2 || offered[0].Kind != artifactdelete.CopyRawSlot || offered[1].Kind != artifactdelete.CopyArtifact ||
		offered[0].SessionID != 101 || offered[1].ArtifactID != 201 {
		t.Fatalf("Raw slot and artifact namespace were not offered in order: %+v", offered)
	}
	lease := f.claimRaw(t, execute)
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointPending {
		t.Fatalf("Run copy without Compute absence completed the component: %v, %v", result, err)
	}
	f.assertRawCondition(t, `SELECT NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
	if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)

	f.verifyRuntime(t, execute)
	offered = f.finishCopies(t, execute)
	if len(offered) != 1 || offered[0].Kind != artifactdelete.CopyRun || offered[0].RunID != "00000000-0000-0000-0000-000000000301" {
		t.Fatalf("Run copy was not offered after Compute absence: %+v", offered)
	}

	lease = f.claimRaw(t, execute)
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("checkpoint was not recorded: %v, %v", result, err)
	}
	lease = f.claimRaw(t, execute)
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointAlreadyRecorded {
		t.Fatalf("durable checkpoint did not survive a new claim: %v, %v", result, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT count(*)=3 AND bool_and(verified_at IS NOT NULL) FROM trading_deletion_copy_tasks WHERE request_id=$1)
   AND EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='TEMPORARY_COPIES')`, rawRequestID)
}

func TestRawArtifactCopiesPendingResultRetriesWithoutProof(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)
	lease := f.claimRaw(t, execute)
	plan, err := execute.PlanCopy(f.context, lease)
	if err != nil || plan.Target == nil {
		t.Fatalf("expected a copy: %v", err)
	}

	foreign := *plan.Target
	foreign.SessionID++
	if err := execute.FinishCopy(f.context, lease, foreign, artifactdelete.CopyAbsent); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("a foreign copy target was accepted: %v", err)
	}
	if err := execute.FinishCopy(f.context, lease, *plan.Target, artifactdelete.CopyPending); err != nil {
		t.Fatal(err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT next_attempt_at>clock_timestamp() AND execution_lease_token IS NULL AND attempt_count=0
        FROM trading_deletion_requests WHERE id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_copy_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`, rawRequestID)
	if err := execute.FinishCopy(f.context, lease, *plan.Target, artifactdelete.CopyAbsent); !errors.Is(err, artifactdelete.ErrLeaseLost) {
		t.Fatalf("released lease stored a result: %v", err)
	}
}

func TestRawArtifactCopiesWaitForGoUploadCandidate(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `
INSERT INTO trading_raw_upload_candidates(storage_id,object_key,artifact_id,owner_member_id,trading_book_id,import_session_id,session_generation,expires_at)
VALUES ('00000000-0000-0000-0000-000000000241','pending-copy',201,9007199254740993,9223372036854775807,101,4,now())`)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)

	if offered := f.finishCopies(t, execute); len(offered) != 0 {
		t.Fatalf("copies were purged while the upload candidate remained: %+v", offered)
	}
	f.exec(t, `DELETE FROM trading_raw_upload_candidates WHERE artifact_id=201`)
	if offered := f.finishCopies(t, execute); len(offered) != 2 {
		t.Fatalf("copies were not offered after candidate reconciliation: %+v", offered)
	}
}

func TestRawArtifactCopiesRejectChangedCapturedSet(t *testing.T) {
	t.Run("missing copy row", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		f.startReleased(t, execute)
		f.exec(t, `DELETE FROM trading_deletion_copy_tasks WHERE request_id=$1 AND scope_type='RUN'`, rawRequestID)
		lease := f.claimRaw(t, execute)
		if _, err := execute.VerifyTemporaryCopies(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("an incomplete copy set was accepted: %v", err)
		}
	})

	t.Run("extra copy row", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		f.startReleased(t, execute)
		f.exec(t, `INSERT INTO trading_deletion_copy_tasks(request_id,scope_type,scope_id,artifact_role) VALUES ($1,'SESSION','101','')`, rawRequestID)
		lease := f.claimRaw(t, execute)
		if _, err := execute.VerifyTemporaryCopies(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("an unrelated copy row was accepted: %v", err)
		}
	})

	t.Run("future proof time", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		f.startReleased(t, execute)
		f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=now()+interval '1 hour' WHERE request_id=$1 AND scope_type='RAW_SLOT'`, rawRequestID)
		lease := f.claimRaw(t, execute)
		if _, err := execute.VerifyTemporaryCopies(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("a future proof time was accepted: %v", err)
		}
	})

	t.Run("unresolved Run input", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.exec(t, `UPDATE trading_normalization_runs SET input_json='{}' WHERE id='00000000-0000-0000-0000-000000000301'`)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		f.startReleased(t, execute)
		lease := f.claimRaw(t, execute)
		if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointPending {
			t.Fatalf("unresolved input allowed the component: %v, %v", result, err)
		}
	})
}

func TestRawArtifactCopiesRollBackCheckpointAndLeaseReleaseTogether(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)
	f.finishCopies(t, execute)
	f.verifyRuntime(t, execute)
	f.finishCopies(t, execute)
	lease := f.claimRaw(t, execute)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT reject_copies CHECK (component<>'TEMPORARY_COPIES')`)
	if _, err := execute.VerifyTemporaryCopies(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("checkpoint storage fault was not returned: %v", err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT version=$2 AND execution_lease_token IS NOT NULL FROM trading_deletion_requests WHERE id=$1)
    AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='TEMPORARY_COPIES')`, rawRequestID, lease.Version)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT reject_copies`)
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("original lease could not retry after rollback: %v, %v", result, err)
	}
}

func TestRawArtifactCopyFilesAreRemovedUnderTheirFencesAndKeepOtherInputs(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)

	core, native, runs := t.TempDir(), t.TempDir(), t.TempDir()
	for _, name := range []string{filepath.Join(core, "objects"), filepath.Join(core, "staging"),
		filepath.Join(core, "workspaces", "control"), filepath.Join(core, "workspaces", "data"),
		filepath.Join(native, "objects"), filepath.Join(native, "go-upload-staging"),
		filepath.Join(native, "go-upload-discard"), filepath.Join(native, "go-upload-locks"),
		filepath.Join(runs, "control")} {
		if err := os.MkdirAll(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeSessionCopyFile(t, filepath.Join(native, "go-upload-storage-id"), sessionCopyStorageID)
	slot := filepath.Join(core, "workspaces", "data", artifactCopyHash("RAW:101:TRADE_HISTORY"), "copy-slot.tmp")
	namespace := filepath.Join(core, "workspaces", "data", artifactCopyHash("ARTIFACT:201"), "copy-artifact.tmp")
	run := filepath.Join(runs, "data", artifactCopyHash("RUN:00000000-0000-0000-0000-000000000301"), "copy-run.tmp")
	otherSlot := filepath.Join(core, "workspaces", "data", artifactCopyHash("RAW:101:POSITION_HISTORY"), "other-slot.tmp")
	otherRun := filepath.Join(runs, "data", artifactCopyHash("RUN:00000000-0000-0000-0000-000000000399"), "other-run.tmp")
	for _, name := range []string{slot, namespace, run, otherSlot, otherRun} {
		writeSessionCopyFile(t, name, "fixture")
	}

	process, closeFiles, err := recorddeletion.PrepareRawArtifactCopies(f.db.Pool, f.runner, runs, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)

	step := func() artifactdelete.CopyProgress {
		lease := f.claimRaw(t, execute)
		progress, err := process(f.context, lease)
		if err != nil {
			t.Fatal(err)
		}
		return progress
	}
	for _, kind := range []artifactdelete.CopyKind{artifactdelete.CopyRawSlot, artifactdelete.CopyArtifact} {
		if progress := step(); progress.Copy == nil || progress.Copy.Kind != kind {
			t.Fatalf("expected %s copy: %+v", kind, progress)
		}
	}
	if progress := step(); progress.Copy != nil || progress.Checkpoint != artifactdelete.CheckpointPending {
		t.Fatalf("Run copy completed before Compute absence: %+v", progress)
	}
	// A pending checkpoint keeps the lease, so release it as an expired worker would.
	f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_token=NULL,execution_lease_expires_at=NULL,
next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
	f.verifyRuntime(t, execute)
	if progress := step(); progress.Copy == nil || progress.Copy.Kind != artifactdelete.CopyRun {
		t.Fatalf("expected Run copy: %+v", progress)
	}
	if progress := step(); progress.Checkpoint != artifactdelete.CheckpointRecorded {
		t.Fatalf("checkpoint was not recorded: %+v", progress)
	}

	for _, name := range []string{slot, namespace, run} {
		if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("captured copy remains: %s, %v", filepath.Base(name), err)
		}
	}
	for _, name := range []string{otherSlot, otherRun} {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("an unrelated copy was removed: %s, %v", filepath.Base(name), err)
		}
	}
}
