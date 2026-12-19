package bookdeletion_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

const sessionRequestID = rawRequestID - 1

// blockSessionAfterRaw commits what an ImportSession deletion admission leaves
// behind after a Raw-only admission. Go does not admit Session deletion yet, so
// the rows follow the ADR-100 admission design.
func (f fixture) blockSessionAfterRaw(t *testing.T, scope string) {
	t.Helper()

	f.exec(t, `
UPDATE trading_import_sessions
SET deletion_pending=true,deletion_generation=deletion_generation+1,version=version+1 WHERE id=101`)
	f.exec(t, `
INSERT INTO trading_deletion_requests
    (id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
     account_count,book_count,import_session_count,artifact_count,ledger_revision_count,analysis_run_count,reprocessing_run_count,
     revoked_at,requested_at,updated_at,backup_purge_due_at)
SELECT $1,r.owner_member_id,'TRADING_IMPORT_SESSION',s.id,$2,'REQUESTED',s.deletion_generation,
       0,0,1,1,0,0,0,r.revoked_at,r.requested_at,r.updated_at,r.backup_purge_due_at
FROM trading_deletion_requests r CROSS JOIN trading_import_sessions s WHERE r.id=$3 AND s.id=101`,
		sessionRequestID, scope, rawRequestID)
	f.exec(t, `
INSERT INTO trading_deleted_resources (owner_member_id,target_type,target_id,deletion_request_id)
SELECT owner_member_id,target_type,target_id,id FROM trading_deletion_requests WHERE id=$1`, sessionRequestID)
	f.exec(t, `
INSERT INTO trading_deletion_object_tasks (request_id,artifact_id,session_id,artifact_role,object_key)
SELECT $1,artifact_id,session_id,artifact_role,object_key FROM trading_deletion_object_tasks WHERE request_id=$2`,
		sessionRequestID, rawRequestID)
}

// A Session block that commits after the Raw-only admission captures the same
// original and advances the Session generation. Raw-only still owns the cleanup;
// waiting here would deadlock with a Session request that waits for it.
func TestRawArtifactContinuesToCompletionAfterTheImportSessionIsBlocked(t *testing.T) {
	for _, scope := range []string{"IMPORT_SESSION_SUBTREE", "IMPORT_SUBTREE"} {
		t.Run(scope, func(t *testing.T) {
			f := setupRawAdmission(t)
			execute := f.rawExecution(t)
			f.withKeyColumns(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
			f.admitRawForExecution(t)
			f.blockSessionAfterRaw(t, scope)

			f.proveAfterAdmission(t, execute)
			f.removeAfterProof(t, execute)
			if result, err := execute.VerifyRawKeys(f.context, f.claimRaw(t, execute)); err != nil || result != artifactdelete.CheckpointRecorded {
				t.Fatalf("keys were not recorded under a blocked Session: %v, %v", result, err)
			}
			if done, err := execute.Complete(f.context, f.claimRaw(t, execute)); err != nil || !done {
				t.Fatalf("Raw-only did not complete under a blocked Session: %v, %v", done, err)
			}
			f.assertRawCondition(t, `
SELECT (SELECT state FROM trading_deletion_requests WHERE id=$1)='COMPLETED'
   AND (SELECT state FROM trading_deletion_requests WHERE id=$2)='REQUESTED'`, rawRequestID, sessionRequestID)
		})
	}
}
