package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

const firstRevision = "00000000-0000-0000-0000-000000000501"
const otherRevision = "00000000-0000-0000-0000-000000000502"
const coreSpool = "refinvest-trading-result-spool"

func TestBookLegacyCopyRecordsRevisionAndAllPreparedSpools(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	options := recorddeletion.LegacyCopyOptions{
		RevisionArtifactRoot: t.TempDir(),
		AnalysisInputRoot:    t.TempDir(),
		CoreWorkspaceRoot:    t.TempDir(),
		CoreResultTempRoots:  []string{t.TempDir(), t.TempDir()},
	}
	if err := os.Mkdir(filepath.Join(options.CoreWorkspaceRoot, "control"), 0700); err != nil {
		t.Fatal(err)
	}
	key := artifactCopyHash("REVISION:" + firstRevision)
	workspaceFile := filepath.Join(options.CoreWorkspaceRoot, "data", key, "copy-revision.tmp")
	ledger := "ledgerRevisionContent-" + strings.Repeat("a", 64) + ".json"
	manifest := "reconciliationManifest-" + strings.Repeat("b", 64) + ".json"
	artifactFile := filepath.Join(options.RevisionArtifactRoot, firstRevision, ledger)
	manifestFile := filepath.Join(options.RevisionArtifactRoot, firstRevision, manifest)
	buildFile := filepath.Join(options.RevisionArtifactRoot, firstRevision, ".building-123.tmp")
	unknownFile := filepath.Join(options.RevisionArtifactRoot, firstRevision, "unclassified")
	foreignFile := filepath.Join(options.RevisionArtifactRoot, otherRevision, ledger)
	spoolFile := filepath.Join(options.CoreResultTempRoots[1], coreSpool, "payload-123.spool")
	for _, name := range []string{workspaceFile, artifactFile, manifestFile, buildFile, unknownFile, foreignFile, spoolFile} {
		writeSessionCopyFile(t, name, "fixture")
	}
	purge, closeFiles, err := bootstrap.PrepareBookLegacyCopyWorker(f.db.Pool, f.runner, options)
	if err != nil {
		t.Fatal("prepare legacy copy worker:", err)
	}
	t.Cleanup(closeFiles)
	expect := func(lease bookdelete.Lease, want bookdelete.CopyResult) {
		t.Helper()
		if result, err := purge(f.context, lease); result != want || err != nil {
			t.Fatalf("unexpected copy result: %v, %v, want %v", result, err, want)
		}
	}

	expect(lease, bookdelete.CopyPending)
	assertLegacyCopyEvidence(t, f, false, false)
	for _, name := range []string{workspaceFile, artifactFile, manifestFile, buildFile} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Fatalf("known Revision file remains: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(options.CoreWorkspaceRoot, "control", key+".deleted")); err != nil {
		t.Fatal("Revision workspace was not fenced:", err)
	}
	requireCopyFile(t, unknownFile)
	if err := os.Remove(unknownFile); err != nil {
		t.Fatal(err)
	}
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyAbsent)
	assertLegacyCopyEvidence(t, f, true, false)

	// The first JVM temp root has no spool. A second root still blocks evidence.
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyPending)
	assertLegacyCopyEvidence(t, f, true, false)
	requireCopyFile(t, spoolFile)
	if err := os.Remove(spoolFile); err != nil {
		t.Fatal(err)
	}
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyAbsent)
	assertLegacyCopyEvidence(t, f, true, true)
	requireCopyFile(t, foreignFile)
	expect(nextSessionCopyClaim(t, f, worker), bookdelete.CopyNoWork)
}

func TestBookLegacyCopyRejectsForeignRevisionAndExpiredReceipt(t *testing.T) {
	t.Run("foreign Revision", func(t *testing.T) {
		f := setupBookWorker(t)
		worker, lease := claimRuntimePlan(t, f)
		f.exec(t, `UPDATE trading_deletion_revision_tasks SET revision_id=$2 WHERE request_id=$1`, requestID, otherRevision)
		result, err := worker.ProcessLegacyCopy(f.context, lease, func(context.Context, bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
			t.Fatal("foreign Revision reached storage")
			return bookdelete.CopyAbsent, nil
		})
		if result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrIntegrity) {
			t.Fatalf("foreign Revision was not refused: %v, %v", result, err)
		}
	})
	t.Run("expired lease after revision I/O", func(t *testing.T) {
		f := setupBookWorker(t)
		worker, lease := claimRuntimePlan(t, f)
		result, err := worker.ProcessLegacyCopy(f.context, lease, func(_ context.Context, target bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
			if target.Kind != bookdelete.LegacyRevisionFiles || target.RevisionID != firstRevision {
				t.Fatalf("unexpected target: %+v", target)
			}
			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, requestID)
			return bookdelete.CopyAbsent, nil
		})
		if result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrLeaseLost) {
			t.Fatalf("expired lease accepted prior proof: %v, %v", result, err)
		}
		assertLegacyCopyEvidence(t, f, false, false)
	})
}

func TestBookLegacySpoolWriteRollsBackLeaseRelease(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	f.exec(t, `UPDATE trading_deletion_revision_tasks SET verified_at=clock_timestamp() WHERE request_id=$1`, requestID)
	f.exec(t, `ALTER TABLE trading_deletion_worksets ADD CHECK (legacy_copies_verified_at IS NULL)`)
	result, err := worker.ProcessLegacyCopy(f.context, lease, func(_ context.Context, target bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
		if target.Kind != bookdelete.LegacyResultSpool || target.RevisionID != "" {
			t.Fatalf("unexpected target: %+v", target)
		}
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("failed spool evidence escaped: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatal("spool write failure did not roll back lease release:", err)
	}
	assertLegacyCopyEvidence(t, f, true, false)
}

func assertLegacyCopyEvidence(t *testing.T, f fixture, revision, spool bool) {
	t.Helper()
	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT (verified_at IS NOT NULL)=$2 FROM trading_deletion_revision_tasks
        WHERE request_id=$1 AND revision_id='00000000-0000-0000-0000-000000000501')
       AND (SELECT (legacy_copies_verified_at IS NOT NULL)=$3 FROM trading_deletion_worksets WHERE request_id=$1)
       AND EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE id='00000000-0000-0000-0000-000000000501')
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_copy_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, requestID, revision, spool).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected legacy copy evidence: %t, %v", exact, err)
	}
}
