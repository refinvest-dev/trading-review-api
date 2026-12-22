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

const rawOriginalID = "00000000-0000-4000-8000-0000000002a1"
const rawOriginalKey = "objects/" + rawOriginalID

// provePriorComponents admits the request with a canonical locator and records
// the Compute and temporary-copy evidence that the later phases require.
func (f fixture) provePriorComponents(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)
	f.proveAfterAdmission(t, execute)
}

// proveAfterAdmission records the prior component evidence for an admitted request.
func (f fixture) proveAfterAdmission(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	f.startReleased(t, execute)
	f.finishCopies(t, execute)
	f.verifyRuntime(t, execute)
	f.finishCopies(t, execute)
	lease := f.claimRaw(t, execute)
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("temporary copy checkpoint: %v, %v", result, err)
	}
}

func (f fixture) enterObjects(t *testing.T, execute artifactdelete.Execution) artifactdelete.Lease {
	t.Helper()
	lease := f.claimRaw(t, execute)
	primary, err := execute.BeginPrimaryPurge(f.context, lease)
	if err != nil || primary.Phase != artifactdelete.PhasePurgingPrimary || primary.Token != lease.Token {
		t.Fatalf("primary phase: %+v, %v", primary.Phase, err)
	}
	objects, err := execute.BeginObjectPurge(f.context, primary)
	if err != nil || objects.Phase != artifactdelete.PhasePurgingObjects || objects.Version != primary.Version+1 {
		t.Fatalf("object phase: %+v, %v", objects.Phase, err)
	}

	return objects
}

func TestRawArtifactPhasesNeedBothEarlierComponentsAndRecoverTheCommittedTransition(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)

	lease := f.claimRaw(t, execute)
	if _, err := execute.BeginPrimaryPurge(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("phase advanced without evidence: %v", err)
	}
	if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
	f.finishCopies(t, execute)
	f.verifyRuntime(t, execute)
	f.finishCopies(t, execute)
	lease = f.claimRaw(t, execute)
	if _, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil {
		t.Fatal(err)
	}

	lease = f.claimRaw(t, execute)
	first, err := execute.BeginPrimaryPurge(f.context, lease)
	if err != nil {
		t.Fatal(err)
	}
	again, err := execute.BeginPrimaryPurge(f.context, lease)
	if err != nil || again != first {
		t.Fatalf("same token did not recover the committed phase: %v", err)
	}
	if _, err := execute.BeginObjectPurge(f.context, lease); !errors.Is(err, artifactdelete.ErrInvalidArgument) {
		t.Fatalf("wrong source phase was accepted: %v", err)
	}
	f.exec(t, `UPDATE trading_source_artifacts SET retention_status='ACTIVE' WHERE id=201`)
	if _, err := execute.BeginObjectPurge(f.context, first); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("object phase started without the retained pending source: %v", err)
	}
}

func TestRawArtifactOriginalIsRemovedOnlyForItsLocatorAndKeepsTheSourceRow(t *testing.T) {
	f := setupRawAdmission(t)
	execute := f.rawExecution(t)
	f.provePriorComponents(t, execute)
	lease := f.enterObjects(t, execute)
	if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)

	core, native := prepareRawDeleteRoots(t, false)
	original := filepath.Join(core, filepath.FromSlash(rawOriginalKey))
	sibling := filepath.Join(core, "objects", "00000000-0000-4000-8000-0000000002a2")
	writeSessionCopyFile(t, original, "fixture")
	writeSessionCopyFile(t, sibling, "fixture")
	process, closeFiles, err := recorddeletion.PrepareRawArtifactObjects(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)

	progress, err := process(f.context, f.claimRaw(t, execute))
	if err != nil || progress.Object == nil || progress.Object.ObjectKey != rawOriginalKey {
		t.Fatalf("original was not processed: %+v, %v", progress, err)
	}
	if _, err := os.Stat(original); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original remains: %v", err)
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Fatalf("another Artifact's original was removed: %v", err)
	}
	progress, err = process(f.context, f.claimRaw(t, execute))
	if err != nil || progress.Checkpoint != artifactdelete.CheckpointRecorded {
		t.Fatalf("checkpoint was not recorded: %+v, %v", progress, err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_OBJECTS')
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS')
   AND EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND object_key=$2 AND retention_status='DELETION_PENDING')
   AND (SELECT state='PURGING_OBJECTS' AND execution_lease_token IS NULL FROM trading_deletion_requests WHERE id=$1)`,
		rawRequestID, rawOriginalKey)
	progress, err = process(f.context, f.claimRaw(t, execute))
	if err != nil || progress.Checkpoint != artifactdelete.CheckpointAlreadyRecorded {
		t.Fatalf("durable checkpoint did not survive a new claim: %+v, %v", progress, err)
	}
}

func TestRawArtifactOriginalWaitsForSharedLocatorAndRejectsForeignResults(t *testing.T) {
	f := setupRawAdmission(t)
	execute := f.rawExecution(t)
	f.provePriorComponents(t, execute)
	lease := f.enterObjects(t, execute)

	f.exec(t, `UPDATE trading_source_artifacts SET object_key=upper($1) WHERE id=203`, rawOriginalKey)
	plan, err := execute.PlanRawObject(f.context, lease)
	if err != nil || plan.Target != nil {
		t.Fatalf("a locator claimed by another Artifact was offered: %+v, %v", plan, err)
	}
	f.exec(t, `UPDATE trading_source_artifacts SET object_key='sibling-raw' WHERE id=203`)
	plan, err = execute.PlanRawObject(f.context, lease)
	if err != nil || plan.Target == nil {
		t.Fatalf("original was not offered: %+v, %v", plan, err)
	}

	foreign := *plan.Target
	foreign.ArtifactID++
	if err := execute.FinishRawObject(f.context, lease, foreign, artifactdelete.CopyAbsent); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("foreign original was accepted: %v", err)
	}
	if err := execute.FinishRawObject(f.context, lease, *plan.Target, artifactdelete.CopyPending); err != nil {
		t.Fatal(err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT next_attempt_at>clock_timestamp() AND execution_lease_token IS NULL FROM trading_deletion_requests WHERE id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`, rawRequestID)
}

func TestRawArtifactUnresolvedLocatorNeverProvesAbsence(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=NULL WHERE id=201`)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	f.startReleased(t, execute)

	lease := f.claimRaw(t, execute)
	plan, err := execute.PlanCopy(f.context, lease)
	if err != nil || !plan.Unresolved || plan.Target == nil {
		t.Fatalf("an unknown locator lost its unresolved status: %+v, %v", plan, err)
	}
	if err := execute.FinishCopy(f.context, lease, *plan.Target, artifactdelete.CopyAbsent); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("absence was recorded for an unresolved request: %v", err)
	}
	if result, err := execute.VerifyTemporaryCopies(f.context, lease); err != nil || result != artifactdelete.CheckpointPending {
		t.Fatalf("an unresolved request completed the component: %v, %v", result, err)
	}
	if _, err := execute.BeginPrimaryPurge(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("an unknown locator entered the purge phases: %v", err)
	}
}
