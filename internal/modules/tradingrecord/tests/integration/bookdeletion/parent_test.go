package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestBookDeletionParentSurvivesPurgeWithoutSessions(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	addSessionCopyJournal(t, f)
	f.exec(t, `
DELETE FROM trading_normalization_dispatches WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_attempts WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_runs WHERE import_session_id=101;
DELETE FROM trading_source_artifacts WHERE import_session_id=101;
DELETE FROM trading_ledger_revisions WHERE import_session_id=101;
DELETE FROM trading_import_sessions WHERE id=101;`)
	f.exec(t, primaryDataFixture)

	receipt, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID)
	if err != nil || receipt.Affected.ImportSessions != 0 {
		t.Fatalf("admit empty Book: %v, %v", receipt.Affected.ImportSessions, err)
	}
	assertDeletionParent(t, f, true)

	// A pre-upgrade empty Book can still be recovered while its root exists.
	f.exec(t, `DELETE FROM trading_book_deletion_parents WHERE request_id=$1`, requestID)
	f.installRunInventory(t, "recover-parents.sql")
	assertDeletionParent(t, f, true)

	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("confirm runtime: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("confirm copies: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	started, err := worker.BeginPrimaryPurge(f.context, lease)
	assertPrimaryPurgeLease(t, started, err, lease)
	if result, err := worker.PurgePrimary(f.context, *started); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("purge empty Book: %v, %v", result, err)
	}
	assertDeletionParent(t, f, true)

	worker = f.bookWorker(t)
	claimed, err := worker.Claim(f.context, testLease)
	if err != nil || claimed == nil || claimed.AccountID != accountID || claimed.Token == started.Token {
		t.Fatalf("re-claim with retained parent: %v", err)
	}
	if _, err := worker.LoadCheckpoints(f.context, *started); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("old lease still works after re-claim: %v", err)
	}
	wrongParent := *claimed
	wrongParent.AccountID--
	if started, err := worker.BeginObjectPurge(f.context, wrongParent); started != nil || !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("wrong parent authorized retained work: %v", err)
	}
	objects, err := worker.BeginObjectPurge(f.context, *claimed)
	assertObjectPurgeLease(t, objects, err, *claimed)

	// Neither an absent root nor an empty Session workset can invent a parent.
	f.exec(t, `DELETE FROM trading_book_deletion_parents WHERE request_id=$1`, requestID)
	f.installRunInventory(t, "recover-parents.sql")
	assertDeletionParent(t, f, false)
	if _, err := worker.LoadCheckpoints(f.context, *objects); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("missing parent authorized retained work: %v", err)
	}
}

func TestBookDeletionParentRecoversFromMatchingRetainedSessionEvidence(t *testing.T) {
	f, worker, lease := claimObjectPurge(t)
	f.exec(t, `DELETE FROM trading_book_deletion_parents WHERE request_id=$1`, requestID)
	f.installRunInventory(t, "recover-parents.sql")
	f.installRunInventory(t, "recover-parents.sql")
	assertDeletionParent(t, f, true)

	started, err := worker.BeginObjectPurge(f.context, lease)
	assertObjectPurgeLease(t, started, err, lease)
}

func TestBookDeletionWorkerRejectsForeignOrMissingParent(t *testing.T) {
	f := setupBookWorker(t)
	worker := f.bookWorker(t)
	f.exec(t, `UPDATE trading_book_deletion_parents SET owner_member_id=9007199254740994 WHERE request_id=$1`, requestID)
	f.installRunInventory(t, "recover-parents.sql")

	if lease, err := worker.Claim(f.context, testLease); lease != nil || err != nil {
		t.Fatalf("claimed request with a foreign parent: %v", err)
	}
	f.exec(t, `DELETE FROM trading_book_deletion_parents WHERE request_id=$1`, requestID)
	if lease, err := worker.Claim(f.context, testLease); lease != nil || err != nil {
		t.Fatalf("claimed request without a parent: %v", err)
	}
}

func TestBookDeletionParentInsertFailureRollsBackAdmission(t *testing.T) {
	f := setupWrite(t)
	f.exec(t, `ALTER TABLE trading_book_deletion_parents ADD CHECK (false)`)

	receipt, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID)
	if receipt.ID != 0 || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("parent insert failure returned a receipt or wrong error: %v, %v", receipt.ID, err)
	}
	f.assertNoAdmission(t)
}

func assertDeletionParent(t *testing.T, f fixture, want bool) {
	t.Helper()

	var present bool
	err := f.db.Other.QueryRow(f.context, `
SELECT EXISTS (SELECT 1 FROM trading_book_deletion_parents p WHERE p.request_id=$1
    AND p.owner_member_id=$2::text::bigint AND p.account_id=$3 AND p.book_id=$4::text::bigint
    AND p.deletion_generation=1)`, requestID, ownerID, accountID, bookID).Scan(&present)
	if err != nil || present != want {
		t.Fatalf("parent relation present: %t, want %t, err %v", present, want, err)
	}
}
