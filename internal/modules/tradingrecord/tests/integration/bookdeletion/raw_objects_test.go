package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestBookRawObjectPurgesCoreAndGoLocators(t *testing.T) {
	rawKey := artifactCopyHash("RAW:101:TRADE_HISTORY")
	cases := []struct {
		name, locator  string
		native, shared bool
	}{
		{"Core flat", "objects/" + rawCopyObjectID, false, false},
		{"Go scoped", "objects/" + rawKey + "/" + rawCopyObjectID, true, false},
		{"shared mounted root", "objects/" + rawKey + "/" + rawCopyObjectID, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareRawObjectRequest(t, &tc.locator)
			core, native := prepareRawDeleteRoots(t, tc.shared)
			root := core
			if tc.native {
				root = native
			}

			target := filepath.Join(root, tc.locator)
			foreign := filepath.Join(root, "objects", publishingCopyID)
			writeSessionCopyFile(t, target, "fixture")
			writeSessionCopyFile(t, foreign, "fixture")
			run, closeFiles, err := bootstrap.PrepareBookRawObjectWorker(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeFiles)

			check, err := worker.VerifyRawStorage(f.context, lease)
			if check != bookdelete.RawStoragePending || err != nil {
				t.Fatalf("primary DB purge manufactured Object evidence: %v, %v", check, err)
			}
			result, err := run(f.context, lease)
			if result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("original was not verified absent: %v, %v", result, err)
			}
			if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Fatalf("captured original remains: %v", err)
			}
			requireCopyFile(t, foreign)

			next := claimRawObjectPhase(t, f, worker)
			check, err = worker.VerifyRawStorage(f.context, next)
			if check != bookdelete.RawStorageRecorded || err != nil {
				t.Fatalf("verified storage components did not commit: %v, %v", check, err)
			}
			if _, err := worker.LoadCheckpoints(f.context, next); !errors.Is(err, bookdelete.ErrLeaseLost) {
				t.Fatalf("checkpoint commit did not release the lease: %v", err)
			}

			replay := claimRawObjectPhase(t, f, worker)
			check, err = worker.VerifyRawStorage(f.context, replay)
			if check != bookdelete.RawStorageAlreadyRecorded || err != nil {
				t.Fatalf("verified storage components did not replay: %v, %v", check, err)
			}
			components, err := worker.LoadCheckpoints(f.context, replay)
			if err != nil || !slices.Equal(components, []string{
				"COMPUTE_RUNTIME", "DERIVED_RESULTS", "PRIMARY_DATA", "RAW_KEYS", "RAW_OBJECTS", "TEMPORARY_COPIES",
			}) {
				t.Fatalf("unexpected checklist after storage purge: %v, %v", components, err)
			}
		})
	}
}

func TestBookRawObjectProtectsAmbiguousCopiesAndSharedLocator(t *testing.T) {
	locator := "objects/" + artifactCopyHash("RAW:101:TRADE_HISTORY") + "/" + rawCopyObjectID
	f, worker, lease := prepareRawObjectRequest(t, &locator)
	core, native := prepareRawDeleteRoots(t, false)
	for _, root := range []string{core, native} {
		writeSessionCopyFile(t, filepath.Join(root, locator), "fixture")
	}

	run, closeFiles, err := bootstrap.PrepareBookRawObjectWorker(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)
	if result, err := run(f.context, lease); result != bookdelete.CopyPending || err != nil {
		t.Fatalf("two physical originals were not blocked: %v, %v", result, err)
	}
	for _, root := range []string{core, native} {
		requireCopyFile(t, filepath.Join(root, locator))
	}

	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=202`, strings.ToUpper(locator))
	next := nextSessionCopyClaim(t, f, worker)
	result, err := worker.ProcessRawObject(f.context, next, func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		t.Fatal("shared locator reached storage")
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyPending || err != nil {
		t.Fatalf("live locator alias did not remain pending: %v, %v", result, err)
	}
	requireNoRawEvidence(t, f)
}

func TestBookRawObjectNullLocatorDoesNotManufactureProof(t *testing.T) {
	f, worker, lease := prepareRawObjectRequest(t, nil)
	result, err := worker.ProcessRawObject(f.context, lease, func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		t.Fatal("unknown locator reached storage")
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyNoWork || err != nil {
		t.Fatalf("unexpected null locator result: %v, %v", result, err)
	}
	if check, err := worker.VerifyRawStorage(f.context, lease); check != bookdelete.RawStoragePending || err != nil {
		t.Fatalf("unknown locator manufactured evidence: %v, %v", check, err)
	}
	requireNoRawEvidence(t, f)
}

func TestBookRawObjectRechecksLeaseAndLocatorAfterIO(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	cases := []struct {
		name, sql string
		want      error
	}{
		{"locator replaced", `UPDATE trading_deletion_object_tasks SET object_key='other'`, bookdelete.ErrIntegrity},
		{"lease lost", `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()`, bookdelete.ErrLeaseLost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareRawObjectRequest(t, &locator)
			result, err := worker.ProcessRawObject(f.context, lease, func(_ context.Context, target bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
				if target.ObjectKey != locator {
					t.Fatal("wrong original Object")
				}
				f.exec(t, tc.sql)
				return bookdelete.CopyAbsent, nil
			})
			if result != bookdelete.CopyNoWork || !errors.Is(err, tc.want) {
				t.Fatalf("stale proof was accepted: %v, %v", result, err)
			}
			requireNoRawEvidence(t, f)
		})
	}
}

func TestBookRawStorageRequiresKeyAbsenceAndRollsBackBothCheckpoints(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareRawObjectRequest(t, &locator)
	if result, err := worker.ProcessRawObject(f.context, lease, func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		return bookdelete.CopyAbsent, nil
	}); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("could not record fixture Object proof: %v, %v", result, err)
	}

	next := claimRawObjectPhase(t, f, worker)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=202`, locator)
	if check, err := worker.VerifyRawStorage(f.context, next); check != bookdelete.RawStoragePending || err != nil {
		t.Fatalf("a live artifact could satisfy key absence: %v, %v", check, err)
	}

	f.exec(t, `UPDATE trading_source_artifacts SET object_key='foreign-raw' WHERE id=202`)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'RAW_KEYS')`)
	if check, err := worker.VerifyRawStorage(f.context, next); check != bookdelete.RawStoragePending || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("checkpoint failure yielded progress: %v, %v", check, err)
	}
	components, err := worker.LoadCheckpoints(f.context, next)
	if err != nil || slices.Contains(components, "RAW_OBJECTS") || slices.Contains(components, "RAW_KEYS") {
		t.Fatalf("failed checkpoint did not roll back both proofs and lease release: %v, %v", components, err)
	}
}

func TestBookRawObjectStorageFailureUsesRetainedBackoff(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareRawObjectRequest(t, &locator)
	result, err := worker.ProcessRawObject(f.context, lease, func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		return bookdelete.CopyNoWork, bookdelete.ErrRawObjectStorageUnavailable
	})
	var failure *bookdelete.ExecutionFailure
	if result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrRawObjectStorageUnavailable) ||
		!errors.As(err, &failure) || failure.Decision.Terminal || failure.Decision.RetryAfter <= 0 {
		t.Fatalf("storage failure did not schedule retry: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatal("prior lease should be released:", err)
	}
	requireNoRawEvidence(t, f)
}

func TestBookRawObjectRetriesRemovalAfterReceiptRollback(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareRawObjectRequest(t, &locator)
	core, native := prepareRawDeleteRoots(t, false)
	original := filepath.Join(core, locator)
	writeSessionCopyFile(t, original, "fixture")
	run, closeFiles, err := bootstrap.PrepareBookRawObjectWorker(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)

	f.exec(t, "ALTER TABLE trading_deletion_object_tasks ADD CONSTRAINT reject_proof CHECK (verified_at IS NULL)")
	if result, err := run(f.context, lease); result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("failed receipt exposed progress: %v, %v", result, err)
	}
	if _, err = os.Lstat(original); !os.IsNotExist(err) {
		t.Fatalf("expected committed external effect before receipt failed: %v", err)
	}
	requireNoRawEvidence(t, f)
	if _, err = worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatalf("receipt rollback lost lease: %v", err)
	}

	f.exec(t, "ALTER TABLE trading_deletion_object_tasks DROP CONSTRAINT reject_proof")
	if result, err := run(f.context, lease); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("absent original could not be confirmed on retry: %v, %v", result, err)
	}
}

func TestBookRawObjectRefusesLocatorFromAnotherSlot(t *testing.T) {
	locator := "objects/" + artifactCopyHash("RAW:102:TRADE_HISTORY") + "/" + rawCopyObjectID
	f, _, lease := prepareRawObjectRequest(t, &locator)
	core, native := prepareRawDeleteRoots(t, false)
	other := filepath.Join(native, locator)
	writeSessionCopyFile(t, other, "fixture")

	run, closeFiles, err := bootstrap.PrepareBookRawObjectWorker(f.db.Pool, f.runner, core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)
	if result, err := run(f.context, lease); result != bookdelete.CopyNoWork || !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("locator for another Session reached removal: %v, %v", result, err)
	}
	requireCopyFile(t, other)
	requireNoRawEvidence(t, f)
}

func prepareRawObjectRequest(t *testing.T, locator *string) (fixture, *deletion.BookWorker, bookdelete.Lease) {
	t.Helper()
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	addSessionCopyJournal(t, f)
	f.exec(t, primaryDataFixture)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, locator)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal(err)
	}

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
		t.Fatalf("record primary absence: %v, %v", result, err)
	}

	next, err := worker.Claim(f.context, testLease)
	if err != nil || next == nil {
		t.Fatalf("claim after primary purge: %v", err)
	}
	objects, err := worker.BeginObjectPurge(f.context, *next)
	assertObjectPurgeLease(t, objects, err, *next)
	return f, worker, *objects
}

func claimRawObjectPhase(t *testing.T, f fixture, worker *deletion.BookWorker) bookdelete.Lease {
	t.Helper()
	lease, err := worker.Claim(f.context, testLease)
	if err != nil || lease == nil || lease.Phase != bookdelete.PhasePurgingObjects {
		t.Fatalf("could not claim raw storage: %v", err)
	}
	return *lease
}

func prepareRawDeleteRoots(t *testing.T, shared bool) (string, string) {
	t.Helper()

	core, native := t.TempDir(), t.TempDir()
	if shared {
		native = core
	}
	for _, name := range []string{filepath.Join(core, "objects"), filepath.Join(core, "staging"),
		filepath.Join(core, "workspaces", "control"), filepath.Join(core, "workspaces", "data"),
		filepath.Join(native, "objects"), filepath.Join(native, "go-upload-staging"),
		filepath.Join(native, "go-upload-discard"), filepath.Join(native, "go-upload-locks")} {
		if err := os.MkdirAll(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeSessionCopyFile(t, filepath.Join(native, "go-upload-storage-id"), sessionCopyStorageID)

	return core, native
}

func requireNoRawEvidence(t *testing.T, f fixture) {
	t.Helper()

	var untouched bool
	err := f.db.Other.QueryRow(f.context, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1
                   AND component IN ('RAW_OBJECTS','RAW_KEYS'))`, requestID).Scan(&untouched)
	if err != nil || !untouched {
		t.Fatalf("unexpected object or key evidence: %t, %v", untouched, err)
	}
}
