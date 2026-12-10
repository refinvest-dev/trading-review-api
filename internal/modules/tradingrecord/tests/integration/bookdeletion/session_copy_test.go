package bookdeletion_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const sessionCopyStorageID = "00000000-0000-4000-8000-000000000010"
const sessionCopyObjectID = "00000000-0000-4000-8000-000000000081"

func TestBookSessionCopyWaitsForAllUploadPaths(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	f := setupBookWorker(t)
	addSessionCopyJournal(t, f)
	worker, lease := claimRuntimePlan(t, f)

	coreRoot, goRoot := t.TempDir(), t.TempDir()
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("UPLOADS:101")))
	coreFile := filepath.Join(coreRoot, "workspaces", "data", key, "copy-upload.tmp")
	spoolFile := filepath.Join(coreRoot, "staging", "legacy-unattributed")
	retained := filepath.Join(coreRoot, "objects", "unrelated", "keep")
	rawSlot := fmt.Sprintf("%x", sha256.Sum256([]byte("RAW:101:TRADE_HISTORY")))
	goStage := filepath.Join(goRoot, "go-upload-staging", rawSlot+"-"+sessionCopyObjectID)
	for _, dir := range []string{filepath.Join(coreRoot, "workspaces", "control"), filepath.Join(goRoot, "go-upload-discard"), filepath.Join(goRoot, "go-upload-locks"), filepath.Join(goRoot, "objects")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{coreFile, spoolFile, retained, goStage} {
		writeSessionCopyFile(t, name, "fixture")
	}
	writeSessionCopyFile(t, filepath.Join(goRoot, "go-upload-storage-id"), sessionCopyStorageID)
	insertSessionCopyCandidate(t, f, "objects/"+rawSlot+"/"+sessionCopyObjectID)

	purge, closeFiles, err := bootstrap.PrepareBookSessionCopyWorker(f.db.Pool, f.runner, coreRoot, goRoot, sessionCopyStorageID)
	if err != nil {
		t.Fatal("prepare Session copy worker:", err)
	}
	t.Cleanup(closeFiles)
	expectPending := func(lease bookdelete.Lease) {
		t.Helper()
		result, err := purge(f.context, lease)
		if result != bookdelete.CopyPending || err != nil {
			t.Fatalf("partial coverage did not stay pending: %v, %v", result, err)
		}
		assertSessionCopyProof(t, f, false)
	}
	expectPending(lease)
	if _, err := os.Stat(coreFile); err != nil {
		t.Fatal("workspace was touched before candidate cleanup:", err)
	}

	record, err := tradingrecord.New(f.db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	recover, closeRecovery, err := record.PrepareRawUploadRecovery(f.context, f.runner, goRoot, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeRecovery() })
	if n, err := recover(f.context, 1); n != 1 || err != nil {
		t.Fatalf("candidate recovery did not drain the Book: %d, %v", n, err)
	}

	expectPending(nextSessionCopyClaim(t, f, worker))
	if _, err := os.Lstat(coreFile); !os.IsNotExist(err) {
		t.Fatal("targeted Core workspace was not removed:", err)
	}
	if _, err := os.Stat(filepath.Join(coreRoot, "workspaces", "control", key+".deleted")); err != nil {
		t.Fatal("new Core leases were not fenced:", err)
	}
	if err := os.Remove(spoolFile); err != nil {
		t.Fatal("unattributed spool should have remained for the legacy sweeper:", err)
	}

	unclassified := filepath.Join(coreRoot, "objects", key, "unclassified")
	writeSessionCopyFile(t, unclassified, "fixture")
	expectPending(nextSessionCopyClaim(t, f, worker))
	if err := os.Remove(unclassified); err != nil {
		t.Fatal("an unclassified Object should have remained for reconciliation:", err)
	}

	otherSlot := fmt.Sprintf("%x", sha256.Sum256([]byte("RAW:101:POSITION_HISTORY")))
	goOrphan := filepath.Join(goRoot, "go-upload-discard", otherSlot+"-"+sessionCopyObjectID)
	writeSessionCopyFile(t, goOrphan, "")
	expectPending(nextSessionCopyClaim(t, f, worker))
	if err := os.Remove(goOrphan); err != nil {
		t.Fatal("an unjournaled file should have remained for the handover audit:", err)
	}

	result, err := purge(f.context, nextSessionCopyClaim(t, f, worker))
	if result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("scoped Session absence was not committed: %v, %v", result, err)
	}
	assertSessionCopyProof(t, f, true)
	if _, err := os.Stat(retained); err != nil {
		t.Fatal("unrelated Object did not survive:", err)
	}
}

func TestBookSessionCopyRechecksJournalAfterStorage(t *testing.T) {
	f := setupBookWorker(t)
	addSessionCopyJournal(t, f)
	worker, lease := claimRuntimePlan(t, f)
	result, err := worker.ProcessSessionCopy(f.context, lease, func(_ context.Context, session int64) (bookdelete.CopyResult, error) {
		if session != 101 {
			t.Fatalf("unexpected Session %d", session)
		}
		// Simulate a writer that bypassed the upload admission guard.
		insertSessionCopyCandidate(t, f, "objects/invalid-late-candidate")
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyNoWork || err != bookdelete.ErrIntegrity {
		t.Fatalf("copy proof was accepted after an untracked writer: %v, %v", result, err)
	}
	assertSessionCopyProof(t, f, false)
}

func nextSessionCopyClaim(t *testing.T, f fixture, worker *deletion.BookWorker) bookdelete.Lease {
	t.Helper()
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, requestID)
	next, err := worker.Claim(f.context, testLease)
	if err != nil || next == nil {
		t.Fatalf("Session copy retry was not claimable: %v", err)
	}
	return *next
}

func addSessionCopyJournal(t *testing.T, f fixture) {
	t.Helper()
	sql, err := os.ReadFile("../../../../../../migrations/tradingrecord/0001_raw_upload_candidates.sql")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, string(sql))
}

func insertSessionCopyCandidate(t *testing.T, f fixture, key string) {
	t.Helper()
	f.exec(t, `INSERT INTO trading_raw_upload_candidates
(storage_id,object_key,artifact_id,owner_member_id,trading_book_id,import_session_id,session_generation,expires_at)
SELECT $1,$2,991,owner_member_id,trading_book_id,id,deletion_generation,clock_timestamp()+interval '1 hour'
FROM trading_import_sessions WHERE id=101`,
		sessionCopyStorageID, key)
}

func writeSessionCopyFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertSessionCopyProof(t *testing.T, f fixture, verified bool) {
	t.Helper()
	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT (verified_at IS NOT NULL)=$2 FROM trading_deletion_copy_tasks
        WHERE request_id=$1 AND scope_type='SESSION' AND scope_id='101' AND artifact_role='')
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_copy_tasks
                       WHERE request_id=$1 AND (scope_type<>'SESSION' OR scope_id<>'101') AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`,
		requestID, verified).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected Session copy evidence: %t, %v", exact, err)
	}
}
