package bookdeletion_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestBookComputeRuntimeRecordsRunAbsenceAndResumes(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)

	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if result != bookdelete.ComputeRuntimePending || err != nil {
		t.Fatalf("unverified Run did not remain pending: %v, %v", result, err)
	}
	requireNoRuntimeCheckpoint(t, f)

	run := prepareNormalization(t, f, func(w http.ResponseWriter, r *http.Request) {
		verifiedAt := "2026-12-07T15:04:05Z"
		runtimeReply(w, "ABSENT", &verifiedAt, nil)
	})
	if _, err := run(f.context, lease); err != nil {
		t.Fatal("persist Run receipt:", err)
	}

	reclaimed, err := worker.Claim(f.context, testLease)
	if err != nil || reclaimed == nil {
		t.Fatalf("claim after Run receipt: %v, %v", reclaimed, err)
	}
	result, err = worker.VerifyComputeRuntime(f.context, *reclaimed)
	if result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("complete evidence did not commit: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, *reclaimed); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("recorded checkpoint did not release lease: %v", err)
	}

	next, err := worker.Claim(f.context, testLease)
	if err != nil || next == nil || next.Phase != bookdelete.PhaseCancellingJobs || next.Version != reclaimed.Version+1 {
		t.Fatalf("unexpected claim after checkpoint: %v, %v", next, err)
	}
	result, err = worker.VerifyComputeRuntime(f.context, *next)
	if result != bookdelete.ComputeRuntimeAlreadyRecorded || err != nil {
		t.Fatalf("checkpoint replay did not preserve evidence: %v, %v", result, err)
	}
	checkpoints, err := worker.LoadCheckpoints(f.context, *next)
	if err != nil || !slices.Equal(checkpoints, []string{"COMPUTE_RUNTIME"}) {
		t.Fatalf("replay did not preserve lease and checkpoint: %v, %v", checkpoints, err)
	}

	f.exec(t, `UPDATE trading_deletion_checkpoints SET verified_at=verified_at-interval '1 day'
WHERE request_id=$1 AND component='COMPUTE_RUNTIME'`, requestID)
	result, err = worker.VerifyComputeRuntime(f.context, *next)
	if result != bookdelete.ComputeRuntimePending || !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("checkpoint predating Run evidence was accepted: %v, %v", result, err)
	}
}

func TestBookComputeRuntimeVerifiesCapturedEmptyInventory(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	f.exec(t, `DELETE FROM trading_normalization_dispatches WHERE run_id=$1`, firstRunID)
	f.exec(t, `DELETE FROM trading_normalization_attempts WHERE run_id=$1`, firstRunID)
	f.exec(t, `DELETE FROM trading_normalization_runs WHERE id=$1`, firstRunID)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("Book deletion admission:", err)
	}

	worker, lease := claimRuntimePlan(t, f)
	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("captured empty inventory did not record: %v, %v", result, err)
	}
}

func TestBookComputeRuntimeRejectsCorruptOrExpandedInventory(t *testing.T) {
	cases := []struct{ name, sql string }{
		{"missing captured Session", `DELETE FROM trading_deletion_session_tasks`},
		{"missing captured attempts", `DELETE FROM trading_deletion_runtime_tasks`},
		{"different captured source generation", `UPDATE trading_deletion_runtime_tasks SET deletion_generation=9`},
		{"missing captured dispatch", `DELETE FROM trading_deletion_dispatch_tasks`},
		{"late historical attempt", `INSERT INTO trading_normalization_attempts
VALUES ('00000000-0000-0000-0000-000000000301','00000000-0000-0000-0000-000000000404',NULL)`},
		{"Run with conflicting Session scope", `INSERT INTO trading_normalization_runs
VALUES ('00000000-0000-0000-0000-000000000306',101,302,9007199254740994,
        '00000000-0000-0000-0000-000000000406',NULL,2)`},
		{"bad proof timestamp", `UPDATE trading_deletion_runtime_tasks SET verified_at='infinity'`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimRuntimePlan(t, f)
			seedRuntimeProofs(t, f)
			f.exec(t, tc.sql)

			result, err := worker.VerifyComputeRuntime(f.context, lease)
			if result != bookdelete.ComputeRuntimePending || !errors.Is(err, bookdelete.ErrIntegrity) {
				t.Fatalf("invalid evidence was accepted: %v, %v", result, err)
			}
			requireNoRuntimeCheckpoint(t, f)
		})
	}
}

func TestBookComputeRuntimeWaitsForUnverifiedModuleWork(t *testing.T) {
	cases := []struct{ name, sql string }{
		{"Analytics", `INSERT INTO trading_analysis_run_identities VALUES (11,$1::text::bigint,$2::text::bigint)`},
		{"reprocessing", `INSERT INTO trading_reprocessing_run_identities VALUES (21,$1::text::bigint,$2::text::bigint)`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupRunInventory(t)
			f.installRunInventory(t, "reprocessing.sql")
			f.installRunInventory(t, "analysis.sql")
			f.exec(t, tc.sql, ownerID, bookID)
			if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
				t.Fatal("Book deletion admission:", err)
			}

			worker, lease := claimRuntimePlan(t, f)
			seedRuntimeProofs(t, f)
			result, err := worker.VerifyComputeRuntime(f.context, lease)
			if result != bookdelete.ComputeRuntimePending || err != nil {
				t.Fatalf("unverified module work was accepted: %v, %v", result, err)
			}
			requireNoRuntimeCheckpoint(t, f)
		})
	}
}

func TestBookComputeRuntimeWriteRollsBackLeaseRelease(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	seedRuntimeProofs(t, f)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'COMPUTE_RUNTIME')`)

	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if result != bookdelete.ComputeRuntimePending || !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("checkpoint write failure escaped the transaction: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatal("failed checkpoint did not restore the lease:", err)
	}
	requireNoRuntimeCheckpoint(t, f)
}

func TestBookComputeRuntimeChecksLeaseAfterWaitingForScope(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	seedRuntimeProofs(t, f)

	err := expireLeaseWhileWaitingForAccount(t, f, func() error {
		_, err := worker.VerifyComputeRuntime(f.context, lease)
		return err
	})
	if !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("stale lease could certify the workset: %v", err)
	}
	requireNoRuntimeCheckpoint(t, f)
}

func seedRuntimeProofs(t *testing.T, f fixture) {
	t.Helper()
	f.exec(t, `
UPDATE trading_deletion_runtime_tasks t SET verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND t.request_id=r.id`, requestID)
}

func requireNoRuntimeCheckpoint(t *testing.T, f fixture) {
	t.Helper()
	var exists bool
	err := f.db.Other.QueryRow(f.context, `SELECT EXISTS (
SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='COMPUTE_RUNTIME')`, requestID).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("unexpected runtime checkpoint: %t, %v", exists, err)
	}
}
