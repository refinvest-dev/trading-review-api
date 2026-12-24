package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountTemporaryCopiesRemovesOnlyScopedFilesAndRecordsAccountCheckpoint(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	f := accountCopyFixture(t)
	original := "objects/" + artifactCopyHash("RAW:101:TRADE_HISTORY") + "/" + rawCopyObjectID
	f.exec(t, "UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201", original)
	f.exec(t, `
INSERT INTO trading_books (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,
    settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 401,account_id,owner_member_id,venue,'another Book',product_family,position_mode,
    settlement_asset,review_timezone,'ACTIVE',created_at,updated_at
FROM trading_books WHERE id=9223372036854775807;
INSERT INTO trading_import_sessions VALUES (401,401,9007199254740993,0)`)
	worker, lease := startAccountNormalization(t, f)
	book := accountdelete.InternalBook{ID: internalBookID}

	effects, files, spool, originalFile, foreignFile := accountCopyFiles(t, original)
	assertAccountCopiesPending(t, f, worker, lease)
	if result, err := worker.ProcessInternalNormalization(f.context, lease, book, absentNormalization); err != nil || !result.Valid() {
		t.Fatalf("seed the Run proof through the Worker: %+v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)

	for _, file := range files {
		result, err := worker.ProcessInternalBookCopy(f.context, lease, book, effects)
		if err != nil || result != bookdelete.CopyAbsent {
			t.Fatalf("copy removal did not complete: %v, %v", result, err)
		}
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			t.Fatalf("scoped copy remains at %s: %v", filepath.Base(file), err)
		}
		lease = f.claimAccount(t, worker)
	}
	requireCopyFile(t, originalFile)
	requireCopyFile(t, foreignFile)
	if result, err := worker.ProcessInternalBookCopy(f.context, lease, book, effects); err != nil || result != bookdelete.CopyNoWork {
		t.Fatalf("first Book did not stop at its own boundary: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_copy_tasks WHERE request_id=$1 AND scope_type='SESSION'
    AND scope_id='401' AND verified_at IS NULL)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND execution_lease_token IS NOT NULL)`)
	if result, err := worker.ProcessInternalBookCopy(f.context, lease, accountdelete.InternalBook{ID: 401}, effects); err != nil ||
		result != bookdelete.CopyAbsent {
		t.Fatalf("second Book was not processed under its own scope: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	assertAccountCopiesPending(t, f, worker, lease)

	if result, err := worker.CheckLegacyResultSpool(f.context, lease, effects.Revision); err != nil || result != bookdelete.CopyPending {
		t.Fatalf("shared spool should stay pending: %v, %v", result, err)
	}
	requireCopyFile(t, spool)
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND next_attempt_at>statement_timestamp() AND execution_lease_token IS NULL AND attempt_count=0)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_worksets WHERE request_id=$1 AND legacy_copies_verified_at IS NOT NULL)`)
	if err := os.Remove(spool); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, accountRequestID)
	lease = f.claimAccount(t, worker)
	if result, err := worker.CheckLegacyResultSpool(f.context, lease, effects.Revision); err != nil || result != bookdelete.CopyAbsent {
		t.Fatalf("shared spool absence was not recorded: %v, %v", result, err)
	}

	lease = f.claimAccount(t, worker)
	insertSessionCopyCandidate(t, f, "objects/unresolved-upload")
	assertAccountCopiesPending(t, f, worker, lease)
	f.exec(t, `DELETE FROM trading_raw_upload_candidates`)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT fixture_refuses_checkpoint CHECK (false)`)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending ||
		!errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed checkpoint insert exposed a committed result: %v, %v", result, err)
	}
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT fixture_refuses_checkpoint`)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); err != nil || result != bookdelete.TemporaryCopiesRecorded {
		t.Fatalf("complete Account evidence did not commit: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='CANCELLING_JOBS' AND execution_lease_token IS NULL)
AND (SELECT count(*)=1 AND bool_and(component='TEMPORARY_COPIES') FROM trading_deletion_checkpoints WHERE request_id=$1)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE target_type='TRADING_BOOK')`)
	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); err != nil || result != bookdelete.TemporaryCopiesAlreadyRecorded {
		t.Fatalf("restart did not recover the Account checkpoint: %v, %v", result, err)
	}
}

func TestAccountTemporaryCopiesRequiresExactIndependentBookProof(t *testing.T) {
	f, worker, lease, id := prepareAccountDependency(t)
	if _, err := worker.CheckLegacyResultSpool(f.context, lease, absentLegacySpool); err != nil {
		t.Fatal(err)
	}
	lease = f.claimAccount(t, worker)
	assertAccountCopiesPending(t, f, worker, lease)
	if _, err := worker.VerifyBookDependency(f.context, lease, id); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET version=version+1 WHERE id=$1`, requestID)
	assertAccountCopiesPending(t, f, worker, lease)
	if result, err := worker.ProcessInternalBookCopy(f.context, lease,
		accountdelete.InternalBook{ID: id, Generation: 1}, unexpectedBookCopies(t)); result != bookdelete.CopyNoWork ||
		!errors.Is(err, accountdelete.ErrExecutionControl) {
		t.Fatalf("an independent Book reached Account copy execution: %v, %v", result, err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET version=version-1 WHERE id=$1`, requestID)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); err != nil || result != bookdelete.TemporaryCopiesRecorded {
		t.Fatalf("matching independent Book proof should satisfy coverage: %v, %v", result, err)
	}
}

func TestAccountTemporaryCopiesDoesNotCertifyCorruptOrUnverifiedScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want error
	}{
		{"missing copy", `DELETE FROM trading_deletion_copy_tasks WHERE scope_type='RAW_SLOT'`, accountdelete.ErrIntegrity},
		{"foreign Revision", `UPDATE trading_deletion_revision_tasks SET revision_id='00000000-0000-0000-0000-000000000502'`, accountdelete.ErrIntegrity},
		{"future proof", `UPDATE trading_deletion_copy_tasks SET verified_at=clock_timestamp()+interval '1 hour'`, accountdelete.ErrIntegrity},
		{"unverified child", `INSERT INTO trading_deletion_requests
(id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,account_count,book_count,
 import_session_count,artifact_count,ledger_revision_count,analysis_run_count,reprocessing_run_count,
 requested_at,revoked_at,updated_at,backup_purge_due_at)
SELECT 31,owner_member_id,'TRADING_IMPORT_SESSION',101,'IMPORT_SESSION_SUBTREE','FAILED',1,0,0,1,0,0,0,0,
 requested_at,revoked_at,updated_at,backup_purge_due_at FROM trading_deletion_requests`, nil},
		{"shared artifact alias", `UPDATE trading_source_artifacts SET object_key='workspaces/data/` + artifactCopyHash("RAW:101:TRADE_HISTORY") + `/foreign' WHERE id=202`, nil},
		{"module copies", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountCopyFixture(t)
			if tc.name == "module copies" {
				f.exec(t, insertAnalysisIdentity, 11, ownerID, bookID)
			}
			worker, lease := startAccountNormalization(t, f)
			for _, table := range []string{"trading_deletion_copy_tasks", "trading_deletion_revision_tasks", "trading_deletion_runtime_tasks"} {
				f.exec(t, "UPDATE "+table+" t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE t.request_id=r.id")
			}
			f.exec(t, `UPDATE trading_deletion_worksets SET legacy_copies_verified_at=captured_at`)
			if tc.sql != "" {
				f.exec(t, tc.sql)
			}
			if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || !errors.Is(err, tc.want) {
				t.Fatalf("invalid Account scope became a checkpoint: %v, %v", result, err)
			}
			f.expectAccountState(t, `SELECT NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1) AND $2::bigint>0`)
		})
	}
}

func TestAccountTemporaryCopiesRechecksLateUploadBeforeSavingAbsence(t *testing.T) {
	f := accountCopyFixture(t)
	worker, lease := startAccountNormalization(t, f)
	effects := unexpectedBookCopies(t)
	effects.Session = func(ctx context.Context, id int64) (bookdelete.CopyResult, error) {
		if id != 101 {
			t.Fatalf("unexpected Session %d", id)
		}
		if _, err := f.db.Other.Exec(ctx, `SELECT account_id FROM trading_account_controls WHERE account_id=$1 FOR UPDATE NOWAIT`,
			accountID); err != nil {
			t.Fatal("storage ran under a live Account lock:", err)
		}
		insertSessionCopyCandidate(t, f, "objects/late-upload")
		return bookdelete.CopyAbsent, nil
	}
	result, err := worker.ProcessInternalBookCopy(f.context, lease, accountdelete.InternalBook{ID: internalBookID}, effects)
	if result != bookdelete.CopyNoWork || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("late candidate did not invalidate the proof: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND version=1 AND execution_lease_token IS NOT NULL)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_copy_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)
}

func accountCopyFixture(t *testing.T) fixture {
	t.Helper()
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	addSessionCopyJournal(t, f)
	return f
}

func assertAccountCopiesPending(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) {
	t.Helper()
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
		t.Fatalf("incomplete Account scope did not remain pending: %v, %v", result, err)
	}
}

func absentLegacySpool(_ context.Context, target bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
	if target.Kind != bookdelete.LegacyResultSpool || target.RevisionID != "" {
		return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
	}
	return bookdelete.CopyAbsent, nil
}

func absentNormalization(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
	return bookdelete.NormalizationResult{VerifiedAbsentAt: time.Now()}, nil
}

func unexpectedBookCopies(t *testing.T) deletion.AccountBookCopyEffects {
	t.Helper()
	fail := func() (bookdelete.CopyResult, error) {
		t.Error("unexpected physical copy removal")
		return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
	}
	return deletion.AccountBookCopyEffects{
		Run:      func(context.Context, string) (bookdelete.CopyResult, error) { return fail() },
		Session:  func(context.Context, int64) (bookdelete.CopyResult, error) { return fail() },
		Artifact: func(context.Context, bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) { return fail() },
		Revision: func(context.Context, bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) { return fail() },
	}
}

func accountCopyFiles(t *testing.T, original string) (deletion.AccountBookCopyEffects, []string, string, string, string) {
	t.Helper()
	core, native, runs, revisions, temp := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{filepath.Join(core, "workspaces", "control"), filepath.Join(core, "staging"),
		filepath.Join(native, "go-upload-discard"), filepath.Join(native, "go-upload-staging"),
		filepath.Join(native, "go-upload-locks"), filepath.Join(native, "objects"), filepath.Join(runs, "control")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeSessionCopyFile(t, filepath.Join(native, "go-upload-storage-id"), sessionCopyStorageID)
	files := []string{
		filepath.Join(runs, "data", artifactCopyHash("RUN:"+firstRunID), "copy-scoped.tmp"),
		filepath.Join(core, "workspaces", "data", artifactCopyHash("UPLOADS:101"), "copy-session.tmp"),
		filepath.Join(core, "workspaces", "data", artifactCopyHash("RAW:101:TRADE_HISTORY"), "copy-slot.tmp"),
		filepath.Join(core, "workspaces", "data", artifactCopyHash("ARTIFACT:201"), "copy-artifact.tmp"),
		filepath.Join(revisions, firstRevision, "ledgerRevisionContent-"+strings.Repeat("a", 64)+".json"),
	}
	spool := filepath.Join(temp, coreSpool, "fixture.spool")
	originalFile := filepath.Join(core, filepath.FromSlash(original))
	foreignFile := filepath.Join(runs, "data", artifactCopyHash("RUN:"+secondRunID), "copy-foreign.tmp")
	for _, name := range append(files, spool, originalFile, foreignFile) {
		writeSessionCopyFile(t, name, "fixture")
	}

	run, closeRun, err := recorddeletion.PrepareRunCopyPurge(runs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeRun)
	session, closeSession, err := recorddeletion.PrepareSessionCopyPurge(core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeSession)
	artifact, closeArtifact, err := recorddeletion.PrepareArtifactCopyPurge(core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeArtifact)
	legacy, closeLegacy, err := recorddeletion.PrepareLegacyCopyPurge(recorddeletion.LegacyCopyOptions{
		RevisionArtifactRoot: revisions, AnalysisInputRoot: t.TempDir(), CoreWorkspaceRoot: runs,
		CoreResultTempRoots: []string{temp},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLegacy)
	return deletion.AccountBookCopyEffects{Run: run, Session: session, Artifact: artifact, Revision: legacy},
		files, spool, originalFile, foreignFile
}
