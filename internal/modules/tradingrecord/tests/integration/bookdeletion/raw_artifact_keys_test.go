package bookdeletion_test

import (
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

// withKeyColumns gives the minimal fixture the Core key columns that the
// terminal transition clears.
func (f fixture) withKeyColumns(t *testing.T) {
	t.Helper()
	f.exec(t, `
ALTER TABLE trading_source_artifacts ADD COLUMN wrapped_dek bytea, ADD COLUMN key_version text,
    ADD COLUMN filename text, ADD COLUMN deleted_at timestamptz, ADD COLUMN deletion_failure text;
UPDATE trading_source_artifacts SET wrapped_dek='\x01',key_version='k1',filename='a.csv' WHERE id=201`)
}

// removeOriginal runs the object phase with real temporary roots and leaves the
// request unleased in PURGING_OBJECTS with RAW_OBJECTS recorded.
func (f fixture) removeOriginal(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	f.withKeyColumns(t)
	f.provePriorComponents(t, execute)
	f.removeAfterProof(t, execute)
}

// removeAfterProof removes the original once the prior components are proven.
func (f fixture) removeAfterProof(t *testing.T, execute artifactdelete.Execution) {
	t.Helper()
	lease := f.enterObjects(t, execute)
	if _, err := execute.Defer(f.context, lease, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)

	core, native := prepareRawDeleteRoots(t, false)
	writeSessionCopyFile(t, core+"/"+rawOriginalKey, "fixture")
	process, closeFiles, err := tradingrecord.PrepareRawArtifactObjects(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)
	for _, want := range []bool{true, false} {
		progress, err := process(f.context, f.claimRaw(t, execute))
		if err != nil || (progress.Object != nil) != want {
			t.Fatalf("object phase: %+v, %v", progress, err)
		}
	}
}

func TestRawArtifactKeysAndCompletionKeepTheRetainedRowAndOriginalCounts(t *testing.T) {
	f := setupRawAdmission(t)
	execute := f.rawExecution(t)
	f.removeOriginal(t, execute)

	lease := f.claimRaw(t, execute)
	if result, err := execute.VerifyRawKeys(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("keys were not recorded: %v, %v", result, err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND retention_status='DELETED' AND object_key IS NULL
        AND wrapped_dek IS NULL AND key_version IS NULL AND filename IS NULL AND deleted_at IS NOT NULL AND import_session_id=101)
   AND EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=203 AND retention_status='ACTIVE' AND object_key='sibling-raw')
   AND NOT EXISTS(SELECT 1 FROM trading_artifact_read_grants WHERE artifact_id=201)
   AND (SELECT count(*)=4 FROM trading_deletion_checkpoints WHERE request_id=$1)
   AND (SELECT execution_lease_token IS NULL AND state='PURGING_OBJECTS' FROM trading_deletion_requests WHERE id=$1)`, rawRequestID)

	lease = f.claimRaw(t, execute)
	if result, err := execute.VerifyRawKeys(f.context, lease); err != nil || result != artifactdelete.CheckpointAlreadyRecorded {
		t.Fatalf("durable keys did not survive a new claim: %v, %v", result, err)
	}
	done, err := execute.Complete(f.context, lease)
	if err != nil || !done {
		t.Fatalf("request was not completed: %v, %v", done, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT state='COMPLETED' AND completed_at IS NOT NULL AND execution_lease_token IS NULL
        AND backup_purge_due_at=completed_at+interval '720 hours' AND artifact_count=1 AND book_count=0
        AND next_attempt_at='infinity' FROM trading_deletion_requests WHERE id=$1)
   AND EXISTS(SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_id=201)
   AND EXISTS(SELECT 1 FROM trading_deletion_worksets WHERE request_id=$1)`, rawRequestID)
	if again, err := execute.Claim(f.context, time.Minute); err != nil || again != nil {
		t.Fatalf("a completed request was claimed again: %v, %v", again != nil, err)
	}
}

func TestRawArtifactKeysWaitForOriginalAbsenceAndCompletionWaitsForKeys(t *testing.T) {
	f := setupRawAdmission(t)
	execute := f.rawExecution(t)
	f.withKeyColumns(t)
	f.provePriorComponents(t, execute)
	lease := f.enterObjects(t, execute)

	if result, err := execute.VerifyRawKeys(f.context, lease); err != nil || result != artifactdelete.CheckpointPending {
		t.Fatalf("keys changed before the original was absent: %v, %v", result, err)
	}
	if done, err := execute.Complete(f.context, lease); err != nil || done {
		t.Fatalf("request completed without raw evidence: %v, %v", done, err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND retention_status='DELETION_PENDING' AND wrapped_dek IS NOT NULL)
   AND (SELECT execution_lease_token IS NOT NULL FROM trading_deletion_requests WHERE id=$1)`, rawRequestID)
}

func TestRawArtifactKeysRollBackWithTheCheckpointAndCompletionRejectsLateGrants(t *testing.T) {
	f := setupRawAdmission(t)
	execute := f.rawExecution(t)
	f.removeOriginal(t, execute)
	f.exec(t, `INSERT INTO trading_artifact_read_grants(token_hash,artifact_id,logical_job_id,session_id)
VALUES ('grant-1',201,'00000000-0000-0000-0000-000000000501',101)`)
	lease := f.claimRaw(t, execute)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT reject_keys CHECK (component<>'RAW_KEYS')`)
	if _, err := execute.VerifyRawKeys(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("checkpoint storage fault was not returned: %v", err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND retention_status='DELETION_PENDING' AND wrapped_dek IS NOT NULL)
   AND EXISTS(SELECT 1 FROM trading_artifact_read_grants WHERE artifact_id=201)
   AND (SELECT version=$2 AND execution_lease_token IS NOT NULL FROM trading_deletion_requests WHERE id=$1)`, rawRequestID, lease.Version)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT reject_keys`)
	if result, err := execute.VerifyRawKeys(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("original lease could not retry after rollback: %v, %v", result, err)
	}

	f.exec(t, `INSERT INTO trading_artifact_read_grants(token_hash,artifact_id,logical_job_id,session_id)
VALUES ('late',201,'00000000-0000-0000-0000-000000000502',101)`)
	lease = f.claimRaw(t, execute)
	if done, err := execute.Complete(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) || done {
		t.Fatalf("a late grant did not block completion: %v, %v", done, err)
	}
}
