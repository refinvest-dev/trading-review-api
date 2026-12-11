package bookdeletion_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestBookTemporaryCopiesRecordsOnlyTheComponentAndResumes(t *testing.T) {
	f := temporaryCopiesFixture(t)
	worker, lease := claimRuntimePlan(t, f)

	seedTemporaryCopyProofs(t, f)
	f.exec(t, `UPDATE trading_deletion_worksets SET legacy_copies_verified_at=NULL WHERE request_id=$1`, requestID)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
		t.Fatalf("missing spool was not pending: %v, %v", result, err)
	}
	rejectTemporaryCheckpoint(t, f)
	if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatal("pending aggregation should preserve the current lease:", err)
	}

	seedTemporaryCopyProofs(t, f)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("complete evidence did not commit: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("committed checkpoint did not release the lease: %v", err)
	}
	reclaimed, err := worker.Claim(f.context, testLease)
	if err != nil || reclaimed == nil || reclaimed.Version != lease.Version+1 || reclaimed.Phase != bookdelete.PhaseCancellingJobs {
		t.Fatalf("checkpoint changed phase or lost the request: %v, %v", reclaimed, err)
	}
	checkpoints, err := worker.LoadCheckpoints(f.context, *reclaimed)
	if err != nil || !slices.Equal(checkpoints, []string{"TEMPORARY_COPIES"}) {
		t.Fatalf("unexpected component evidence: %v, %v", checkpoints, err)
	}
	if result, err := worker.VerifyTemporaryCopies(f.context, *reclaimed); result != bookdelete.TemporaryCopiesAlreadyRecorded || err != nil {
		t.Fatalf("replayed aggregation changed the evidence: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, *reclaimed); err != nil {
		t.Fatal("replayed aggregation should preserve the new lease:", err)
	}
}

func TestBookTemporaryCopiesRejectsCorruptEvidence(t *testing.T) {
	cases := []struct{ name, sql string }{
		{"missing copy task", `DELETE FROM trading_deletion_copy_tasks WHERE scope_type='RAW_SLOT'`},
		{"missing revision task", `DELETE FROM trading_deletion_revision_tasks`},
		{"missing runtime and its copy", `DELETE FROM trading_deletion_runtime_tasks; DELETE FROM trading_deletion_copy_tasks WHERE scope_type='RUN'`},
		{"same count wrong revision", `UPDATE trading_deletion_revision_tasks SET revision_id='00000000-0000-0000-0000-000000000502'`},
		{"future item proof", `UPDATE trading_deletion_copy_tasks SET verified_at=clock_timestamp()+interval '1 day'`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := temporaryCopiesFixture(t)
			worker, lease := claimRuntimePlan(t, f)
			seedTemporaryCopyProofs(t, f)
			f.exec(t, tc.sql)
			result, err := worker.VerifyTemporaryCopies(f.context, lease)
			if result != bookdelete.TemporaryCopiesPending || !errors.Is(err, bookdelete.ErrIntegrity) {
				t.Fatalf("corrupt coverage became a checkpoint: %v, %v", result, err)
			}
			rejectTemporaryCheckpoint(t, f)
		})
	}
}

func TestBookTemporaryCopiesWaitsForKnownChildrenAndLateCandidates(t *testing.T) {
	f := temporaryCopiesFixture(t)
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	insertSessionCopyCandidate(t, f, "objects/late-upload")

	expectPending := func() {
		t.Helper()
		if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
			t.Fatalf("unresolved work was not pending: %v, %v", result, err)
		}
		rejectTemporaryCheckpoint(t, f)
	}
	expectPending()
	f.exec(t, `DELETE FROM trading_raw_upload_candidates`)

	f.exec(t, `
INSERT INTO trading_deletion_requests
    (id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
     account_count,book_count,import_session_count,artifact_count,ledger_revision_count,analysis_run_count,reprocessing_run_count,
     revoked_at,requested_at,updated_at,backup_purge_due_at)
SELECT 31,owner_member_id,'TRADING_IMPORT_SESSION',101,'IMPORT_SESSION_SUBTREE','FAILED',1,
       0,0,1,0,0,0,0,revoked_at,requested_at,updated_at,backup_purge_due_at
FROM trading_deletion_requests WHERE id=$1`, requestID)
	expectPending()

	f.exec(t, `UPDATE trading_deletion_requests SET state='COMPLETED', completed_at=updated_at WHERE id=31`)
	expectPending()
	f.exec(t, `
INSERT INTO trading_deletion_checkpoints
SELECT d.id, c.component, d.completed_at FROM trading_deletion_requests d
CROSS JOIN (VALUES ('RAW_OBJECTS'),('RAW_KEYS'),('TEMPORARY_COPIES'),('COMPUTE_RUNTIME'),('PRIMARY_DATA'),('DERIVED_RESULTS')) c(component)
WHERE d.id=31`)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("completed child and independent Book evidence did not record: %v, %v", result, err)
	}
}

func TestBookTemporaryCopiesWaitsForModuleOwnedCopies(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	addSessionCopyJournal(t, f)
	f.exec(t, `INSERT INTO trading_analysis_run_identities VALUES (11,$1::text::bigint,$2::text::bigint)`, ownerID, bookID)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("Book deletion admission:", err)
	}
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
		t.Fatalf("Record copies substituted for module-owned work: %v, %v", result, err)
	}
	rejectTemporaryCheckpoint(t, f)
}

func TestBookTemporaryCopiesWriteRollsBackLeaseRelease(t *testing.T) {
	f := temporaryCopiesFixture(t)
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'TEMPORARY_COPIES')`)
	result, err := worker.VerifyTemporaryCopies(f.context, lease)
	if result != bookdelete.TemporaryCopiesPending || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("checkpoint write failure escaped the transaction: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatal("checkpoint write failure did not restore the same lease:", err)
	}
	rejectTemporaryCheckpoint(t, f)
}

func TestBookTemporaryCopiesChecksExpiryAfterWaitingForBookScope(t *testing.T) {
	f := temporaryCopiesFixture(t)
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)

	err := expireLeaseWhileWaitingForAccount(t, f, func() error {
		_, err := worker.VerifyTemporaryCopies(f.context, lease)
		return err
	})
	if !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("stale lease could certify the workset: %v", err)
	}
	rejectTemporaryCheckpoint(t, f)
}

func temporaryCopiesFixture(t *testing.T) fixture {
	t.Helper()
	f := setupBookWorker(t)
	addSessionCopyJournal(t, f)
	return f
}

func seedTemporaryCopyProofs(t *testing.T, f fixture) {
	t.Helper()
	for _, table := range []string{"trading_deletion_copy_tasks", "trading_deletion_revision_tasks", "trading_deletion_runtime_tasks"} {
		f.exec(t, "UPDATE "+table+" t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=t.request_id", requestID)
	}
	f.exec(t, `
UPDATE trading_deletion_worksets w SET legacy_copies_verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND r.id=w.request_id`, requestID)
}

func rejectTemporaryCheckpoint(t *testing.T, f fixture) {
	t.Helper()
	var exists bool
	err := f.db.Other.QueryRow(f.context, `SELECT EXISTS
(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='TEMPORARY_COPIES')`, requestID).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("unexpected Book temporary copy checkpoint: %t, %v", exists, err)
	}
}
