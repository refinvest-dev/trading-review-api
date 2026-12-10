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

func TestBookRunCopyWorkerPersistsOnlyCapturedWorkspaceProof(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)

	root := t.TempDir()
	key := fmt.Sprintf("%x", sha256.Sum256([]byte("RUN:"+firstRunID)))
	scope := filepath.Join(root, "data", key)
	other := filepath.Join(root, "data", fmt.Sprintf("%x", sha256.Sum256([]byte("UPLOADS:101"))))
	for _, dir := range []string{filepath.Join(root, "control"), scope, other} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(scope, "copy-leased.tmp")
	otherFile := filepath.Join(other, "copy-unrelated.tmp")
	for _, name := range []string{file, otherFile} {
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	purge, closeWorkspace, err := bootstrap.PrepareBookRunCopyWorker(f.db.Pool, f.runner, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeWorkspace)

	f.exec(t, `UPDATE trading_deletion_runtime_tasks SET verified_at=clock_timestamp()
WHERE request_id=$1 AND run_id=$2 AND attempt_token='00000000-0000-0000-0000-000000000403'`, requestID, firstRunID)
	if result, err := purge(f.context, lease); result != bookdelete.RunCopyNoWork || err != nil {
		t.Fatalf("workspace ran before all attempts were verified: %v, %v", result, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("workspace was modified before Normalization proof:", err)
	}
	assertRunCopyProgress(t, f, 0, lease.Version, false)

	verifyRunAttempts(t, f)
	if result, err := purge(f.context, lease); result != bookdelete.RunCopyAbsent || err != nil {
		t.Fatalf("workspace proof unavailable: %v, %v", result, err)
	}
	if _, err := os.Lstat(scope); !os.IsNotExist(err) {
		t.Fatal("captured workspace remains:", err)
	}
	if _, err := os.Stat(otherFile); err != nil {
		t.Fatal("unrelated workspace was modified:", err)
	}
	assertRunCopyProgress(t, f, 1, lease.Version+1, true)

	retry, err := worker.Claim(f.context, testLease)
	if err != nil || retry == nil {
		t.Fatalf("next claim unavailable: %v", err)
	}
	if result, err := purge(f.context, *retry); result != bookdelete.RunCopyNoWork || err != nil {
		t.Fatalf("verified workspace was scheduled again: %v, %v", result, err)
	}
}

func TestBookRunCopyWorkerDefersPendingAndRejectsInvalidMembership(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	verifyRunAttempts(t, f)
	purge := func(context.Context, string) (bookdelete.RunCopyResult, error) {
		return bookdelete.RunCopyPending, nil
	}
	result, err := worker.ProcessRunCopy(f.context, lease, purge)
	if result != bookdelete.RunCopyPending || err != nil {
		t.Fatalf("pending workspace did not schedule retry: %v, %v", result, err)
	}
	assertRunCopyProgress(t, f, 0, lease.Version+1, true)
	if retry, err := worker.Claim(f.context, testLease); err != nil || retry != nil {
		t.Fatalf("workspace was immediately claimable: %v, %v", retry, err)
	}

	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity'`)
	retry, err := worker.Claim(f.context, testLease)
	if err != nil || retry == nil {
		t.Fatalf("workspace retry unavailable: %v", err)
	}
	f.exec(t, `UPDATE trading_deletion_copy_tasks SET scope_id='invalid-run' WHERE scope_type='RUN'`)
	result, err = worker.ProcessRunCopy(f.context, *retry, func(context.Context, string) (bookdelete.RunCopyResult, error) {
		t.Fatal("invalid workspace reached storage")
		return bookdelete.RunCopyAbsent, nil
	})
	if result != bookdelete.RunCopyNoWork || err != bookdelete.ErrIntegrity {
		t.Fatalf("invalid workspace was not rejected: %v, %v", result, err)
	}
}

func TestBookRunCopyWorkerRejectsStaleOrUncommittedProof(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want error
	}{
		{"lost lease", `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()`, bookdelete.ErrLeaseLost},
		{"failed row update", `ALTER TABLE trading_deletion_copy_tasks ADD CHECK (verified_at IS NULL)`, bookdelete.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimRuntimePlan(t, f)
			verifyRunAttempts(t, f)
			result, err := worker.ProcessRunCopy(f.context, lease, func(ctx context.Context, runID string) (bookdelete.RunCopyResult, error) {
				if runID != firstRunID {
					t.Fatalf("unexpected Run %s", runID)
				}
				// A separate connection can acquire the request lock while the purge is running.
				if _, err := f.db.Other.Exec(ctx, "SET LOCAL lock_timeout TO '1s'; "+tc.sql); err != nil {
					t.Fatal("could not establish the post-I/O failure:", err)
				}
				return bookdelete.RunCopyAbsent, nil
			})
			if result != bookdelete.RunCopyNoWork || err != tc.want {
				t.Fatalf("uncommitted storage evidence escaped: %v, %v", result, err)
			}
			assertRunCopyProgress(t, f, 0, lease.Version, false)
		})
	}
}

func verifyRunAttempts(t *testing.T, f fixture) {
	t.Helper()
	f.exec(t, `UPDATE trading_deletion_runtime_tasks SET verified_at=clock_timestamp()
WHERE request_id=$1 AND run_id=$2`, requestID, firstRunID)
}

func assertRunCopyProgress(t *testing.T, f fixture, count int, version int64, released bool) {
	t.Helper()
	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT state='CANCELLING_JOBS' AND version=$2 AND attempt_count=0
               AND (execution_lease_token IS NULL AND execution_lease_expires_at IS NULL)=$4
        FROM trading_deletion_requests WHERE id=$1)
       AND (SELECT count(*)=$3 FROM trading_deletion_copy_tasks
            WHERE request_id=$1 AND scope_type='RUN' AND scope_id=$5 AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_copy_tasks
                       WHERE request_id=$1 AND (scope_type<>'RUN' OR scope_id<>$5) AND verified_at IS NOT NULL)
       AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`,
		requestID, version, count, released, firstRunID).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected Run copy progress: %t, %v", exact, err)
	}
}
