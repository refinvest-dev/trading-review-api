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
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const rawCopyObjectID = "00000000-0000-4000-8000-000000000091"
const publishingCopyID = "00000000-0000-4000-8000-000000000092"

func TestBookArtifactCopiesPreserveCapturedOriginal(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	rawKey := artifactCopyHash("RAW:101:TRADE_HISTORY")
	artifactKey := artifactCopyHash("ARTIFACT:201")
	original := "objects/" + rawKey + "/" + rawCopyObjectID
	f := artifactCopyFixture(t, original)
	worker, lease := claimRuntimePlan(t, f)

	coreRoot, goRoot := t.TempDir(), t.TempDir()
	for _, dir := range []string{filepath.Join(coreRoot, "workspaces", "control"), filepath.Join(coreRoot, "staging"),
		filepath.Join(goRoot, "go-upload-discard"), filepath.Join(goRoot, "go-upload-staging"), filepath.Join(goRoot, "go-upload-locks")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	rawWork := filepath.Join(coreRoot, "workspaces", "data", rawKey, "copy-raw.tmp")
	artifactWork := filepath.Join(coreRoot, "workspaces", "data", artifactKey, "copy-artifact.tmp")
	publishing := filepath.Join(coreRoot, "objects", rawKey, publishingCopyID+".publishing")
	coreOriginal := filepath.Join(coreRoot, original)
	goDuplicate := filepath.Join(goRoot, original)
	unknown := filepath.Join(coreRoot, "objects", artifactKey, "unclassified")
	for _, name := range []string{rawWork, artifactWork, publishing, coreOriginal, goDuplicate, unknown} {
		writeSessionCopyFile(t, name, "fixture")
	}
	writeSessionCopyFile(t, filepath.Join(goRoot, "go-upload-storage-id"), sessionCopyStorageID)

	purge, closeFiles, err := bootstrap.PrepareBookArtifactCopyWorker(f.db.Pool, f.runner, coreRoot, goRoot, sessionCopyStorageID)
	if err != nil {
		t.Fatal("prepare artifact copy worker:", err)
	}
	t.Cleanup(closeFiles)
	expect := func(lease bookdelete.Lease, want bookdelete.CopyResult) {
		t.Helper()
		if result, err := purge(f.context, lease); result != want || err != nil {
			t.Fatalf("unexpected artifact copy outcome: %v, %v, want %v", result, err, want)
		}
	}

	expect(lease, bookdelete.CopyPending)
	assertArtifactCopyEvidence(t, f, false, false)
	for _, name := range []string{rawWork, artifactWork, publishing} {
		requireCopyFile(t, name)
	}

	markSessionCopyVerified(t, f)
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyPending)
	assertArtifactCopyEvidence(t, f, false, false)
	for _, name := range []string{rawWork, publishing} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Fatalf("scoped temporary file remains: %v", err)
		}
	}
	for _, name := range []string{coreOriginal, goDuplicate, artifactWork} {
		requireCopyFile(t, name)
	}

	if err := os.Remove(goDuplicate); err != nil {
		t.Fatal(err)
	}
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyAbsent)
	assertArtifactCopyEvidence(t, f, true, false)

	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyPending)
	requireCopyFile(t, unknown)
	assertArtifactCopyEvidence(t, f, true, false)
	if err := os.Remove(unknown); err != nil {
		t.Fatal(err)
	}
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyAbsent)
	assertArtifactCopyEvidence(t, f, true, true)
	requireCopyFile(t, coreOriginal)
	if _, err := os.Lstat(artifactWork); !os.IsNotExist(err) {
		t.Fatalf("legacy artifact workspace was left behind: %v", err)
	}
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyNoWork)
}

func TestBookArtifactCopyRefusesReferencedTemporaryNamespace(t *testing.T) {
	for _, prefix := range []string{"workspace", "publishing"} {
		t.Run(prefix, func(t *testing.T) {
			f := artifactCopyFixture(t, "objects/retained-original")
			worker, lease := claimRuntimePlan(t, f)
			markSessionCopyVerified(t, f)

			key := artifactCopyHash("RAW:101:TRADE_HISTORY")
			locator := "workspaces/data/" + key + "/copy-foreign.tmp"
			if prefix == "publishing" {
				locator = "objects/" + key + "/" + publishingCopyID + ".publishing"
			}
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=202`, locator)
			result, err := worker.ProcessArtifactCopy(f.context, lease, func(context.Context, bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
				t.Fatal("a referenced temporary namespace reached the purger")
				return bookdelete.CopyAbsent, nil
			})
			if result != bookdelete.CopyNoWork || err != bookdelete.ErrIntegrity {
				t.Fatalf("foreign Object reference was not protected: %v, %v", result, err)
			}
			assertArtifactCopyEvidence(t, f, false, false)
		})
	}
}

func TestBookArtifactCopyAllowsOneOriginalOnSharedMount(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	root := t.TempDir()
	key := artifactCopyHash("RAW:101:TRADE_HISTORY")
	original := "objects/" + key + "/" + rawCopyObjectID
	for _, dir := range []string{"workspaces/control", "workspaces/data", "staging", "go-upload-staging", "go-upload-discard", "go-upload-locks"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeSessionCopyFile(t, filepath.Join(root, original), "fixture")
	writeSessionCopyFile(t, filepath.Join(root, "go-upload-storage-id"), sessionCopyStorageID)
	f := artifactCopyFixture(t, original)
	_, lease := claimRuntimePlan(t, f)
	markSessionCopyVerified(t, f)
	purge, closeFiles, err := bootstrap.PrepareBookArtifactCopyWorker(f.db.Pool, f.runner, root, root, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)
	if result, err := purge(f.context, lease); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("a shared mount was treated as two physical originals: %v, %v", result, err)
	}
	assertArtifactCopyEvidence(t, f, true, false)
	requireCopyFile(t, filepath.Join(root, original))
}

func TestBookArtifactCopyRechecksCapturedObjectAfterIO(t *testing.T) {
	f := artifactCopyFixture(t, "objects/retained-original")
	worker, lease := claimRuntimePlan(t, f)
	markSessionCopyVerified(t, f)
	result, err := worker.ProcessArtifactCopy(f.context, lease, func(_ context.Context, target bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
		if target.Kind != bookdelete.RawSlotCopy || target.ArtifactID != 201 || target.SessionID != 101 || target.Role != "TRADE_HISTORY" {
			t.Fatalf("wrong captured copy: %+v", target)
		}
		f.exec(t, `UPDATE trading_source_artifacts SET object_key='different-key' WHERE id=201`)
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyNoWork || err != bookdelete.ErrIntegrity {
		t.Fatalf("changed locator accepted prior proof: %v, %v", result, err)
	}
	assertArtifactCopyEvidence(t, f, false, false)
}

func artifactCopyHash(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func artifactCopyFixture(t *testing.T, objectKey string) fixture {
	t.Helper()
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	addSessionCopyJournal(t, f)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, objectKey)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("Book deletion admission:", err)
	}
	return f
}

func markSessionCopyVerified(t *testing.T, f fixture) {
	t.Helper()
	f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=clock_timestamp()
WHERE request_id=$1 AND scope_type='SESSION' AND scope_id='101'`, requestID)
}

func requireCopyFile(t *testing.T, name string) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "fixture" {
		t.Fatalf("expected retained fixture file: %v", err)
	}
}

func assertArtifactCopyEvidence(t *testing.T, f fixture, raw, artifact bool) {
	t.Helper()
	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT (verified_at IS NOT NULL)=$2 FROM trading_deletion_copy_tasks
        WHERE request_id=$1 AND scope_type='RAW_SLOT' AND scope_id='101' AND artifact_role='TRADE_HISTORY')
       AND (SELECT (verified_at IS NOT NULL)=$3 FROM trading_deletion_copy_tasks
        WHERE request_id=$1 AND scope_type='ARTIFACT' AND scope_id='201' AND artifact_role='')
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_revision_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, requestID, raw, artifact).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected artifact copy evidence: %t, %v", exact, err)
	}
}
