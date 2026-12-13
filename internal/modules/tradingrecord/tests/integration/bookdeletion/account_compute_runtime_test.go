package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountComputeRuntimeWaitsForAllRunsAndRecoversRecordedCheckpoint(t *testing.T) {
	f := accountRuntimeFixture(t)
	f.exec(t, `
INSERT INTO trading_normalization_runs
VALUES ($1,101,9223372036854775807,9007199254740993,'00000000-0000-0000-0000-000000000404',NULL,5)`, secondRunID)
	worker, lease := startAccountNormalization(t, f)
	book := accountdelete.InternalBook{ID: internalBookID}
	for range 2 {
		requireAccountRuntimePending(t, f, worker, lease)
		result, err := worker.ProcessInternalNormalization(f.context, lease, book, absentNormalization)
		if err != nil || result.VerifiedAbsentAt.IsZero() {
			t.Fatalf("persist Run evidence: %+v, %v", result, err)
		}
		lease = f.claimAccount(t, worker)
	}

	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("complete Runtime evidence did not commit: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='CANCELLING_JOBS' AND execution_lease_token IS NULL)
AND (SELECT count(*)=1 AND bool_and(component='COMPUTE_RUNTIME') FROM trading_deletion_checkpoints WHERE request_id=$1)`)

	next := f.claimAccount(t, worker)
	if next.Version != lease.Version+1 {
		t.Fatalf("checkpoint did not advance the lease version: %d", next.Version)
	}
	if result, err := worker.VerifyComputeRuntime(f.context, next); err != nil || result != bookdelete.ComputeRuntimeAlreadyRecorded {
		t.Fatalf("recorded checkpoint was not recovered: %v, %v", result, err)
	}
	f.exec(t, `UPDATE trading_deletion_checkpoints SET verified_at=verified_at-interval '1 day' WHERE request_id=$1`, accountRequestID)
	if result, err := worker.VerifyComputeRuntime(f.context, next); result != bookdelete.ComputeRuntimePending ||
		!errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("checkpoint predating its proofs was accepted: %v, %v", result, err)
	}
}

func TestAccountComputeRuntimeVerifiesCapturedEmptyInventory(t *testing.T) {
	f := accountRuntimeFixture(t)
	f.exec(t, `
DELETE FROM trading_normalization_dispatches;
DELETE FROM trading_normalization_attempts;
DELETE FROM trading_normalization_runs`)
	worker, lease := startAccountNormalization(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("captured empty runtime did not certify: %v, %v", result, err)
	}
}

func TestAccountComputeRuntimeRejectsCorruptOrLateInventory(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"missing Session", "DELETE FROM trading_deletion_session_tasks"},
		{"missing attempt", "DELETE FROM trading_deletion_runtime_tasks"},
		{"missing dispatch", "DELETE FROM trading_deletion_dispatch_tasks"},
		{"different dispatch key", "UPDATE trading_deletion_dispatch_tasks SET compute_key='unrelated'"},
		{"wrong source generation", "UPDATE trading_deletion_runtime_tasks SET deletion_generation=17"},
		{"wrong Account generation", "UPDATE trading_deletion_runtime_tasks SET current_deletion_generation=17"},
		{"infinite proof", "UPDATE trading_deletion_runtime_tasks SET verified_at='infinity'"},
		{"partial Run proof", "UPDATE trading_deletion_runtime_tasks SET verified_at=NULL WHERE attempt_token='00000000-0000-0000-0000-000000000403'"},
		{"late historical attempt", `INSERT INTO trading_normalization_attempts
VALUES ('00000000-0000-0000-0000-000000000301','00000000-0000-0000-0000-000000000404',NULL)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountRuntimeFixture(t)
			worker, lease := startAccountNormalization(t, f)
			seedAccountRuntimeProofs(t, f)
			f.exec(t, tc.sql)

			if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimePending ||
				!errors.Is(err, accountdelete.ErrIntegrity) {
				t.Fatalf("invalid Runtime scope became a checkpoint: %v, %v", result, err)
			}
			f.requireNoAccountRuntimeCheckpoint(t)
		})
	}
}

func TestAccountComputeRuntimeWaitsForModuleRuns(t *testing.T) {
	for _, tc := range []struct{ name, insert string }{
		{"Analytics", insertAnalysisIdentity},
		{"Reprocessing", insertReprocessingIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := accountRuntimeFixture(t)
			f.exec(t, tc.insert, 11, ownerID, bookID)
			worker, lease := startAccountNormalization(t, f)
			seedAccountRuntimeProofs(t, f)
			requireAccountRuntimePending(t, f, worker, lease)
		})
	}
}

func TestAccountComputeRuntimeWaitsForExactIndependentBookEvidence(t *testing.T) {
	f, worker, lease, id := prepareAccountDependency(t)
	requireAccountRuntimePending(t, f, worker, lease)
	if _, err := worker.VerifyBookDependency(f.context, lease, id); err != nil {
		t.Fatal(err)
	}

	f.exec(t, `UPDATE trading_deletion_requests SET version=version+1 WHERE id=$1`, requestID)
	requireAccountRuntimePending(t, f, worker, lease)
	f.exec(t, `UPDATE trading_deletion_requests SET version=version-1 WHERE id=$1`, requestID)
	f.exec(t, `DELETE FROM trading_deletion_checkpoints
WHERE request_id=$1 AND component='COMPUTE_RUNTIME'`, requestID)
	requireAccountRuntimePending(t, f, worker, lease)
	f.exec(t, `INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
SELECT id,'COMPUTE_RUNTIME',completed_at FROM trading_deletion_requests WHERE id=$1`, requestID)

	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("exact verified Book Runtime scope was not used: %v, %v", result, err)
	}
}

func TestAccountComputeRuntimeRollsBackCheckpointAndRejectsExpiredLease(t *testing.T) {
	f := accountRuntimeFixture(t)
	worker, lease := startAccountNormalization(t, f)
	seedAccountRuntimeProofs(t, f)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT fixture_denies_runtime CHECK (component<>'COMPUTE_RUNTIME')`)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimePending ||
		!errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed insert exposed a checkpoint: %v, %v", result, err)
	}
	f.requireNoAccountRuntimeCheckpoint(t)
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND execution_lease_token IS NOT NULL AND version=1 AND attempt_count=0)`)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT fixture_denies_runtime`)
	control, holder := holdAccountControl(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := worker.VerifyComputeRuntime(f.context, lease)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")
	f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, accountRequestID)
	if err := control.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, done); !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("expired lease could certify the Runtime workset: %v", err)
	}
	f.requireNoAccountRuntimeCheckpoint(t)
}

func TestAccountComputeRuntimeRecoversAfterCommitReplyIsLost(t *testing.T) {
	f := accountRuntimeFixture(t)
	worker, lease := startAccountNormalization(t, f)
	seedAccountRuntimeProofs(t, f)

	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	interrupted := f.db
	interrupted.Pool = wire.Pool
	result, err := bindFixture(t, f.context, interrupted).accountWorker(t).VerifyComputeRuntime(f.context, lease)
	if result != bookdelete.ComputeRuntimePending || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("lost commit reply exposed a confirmed result: %v, %v", result, err)
	}

	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeAlreadyRecorded {
		t.Fatalf("checkpoint was not recoverable after an unknown outcome: %v, %v", result, err)
	}
}

func accountRuntimeFixture(t *testing.T) fixture {
	t.Helper()
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	return f
}

func seedAccountRuntimeProofs(t *testing.T, f fixture) {
	t.Helper()
	f.exec(t, `UPDATE trading_deletion_runtime_tasks t SET verified_at=r.updated_at
FROM trading_deletion_requests r WHERE r.id=$1 AND t.request_id=r.id`, accountRequestID)
}

func requireAccountRuntimePending(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) {
	t.Helper()
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimePending || err != nil {
		t.Fatalf("incomplete Runtime evidence did not remain pending: %v, %v", result, err)
	}
	f.requireNoAccountRuntimeCheckpoint(t)
}

func (f fixture) requireNoAccountRuntimeCheckpoint(t *testing.T) {
	t.Helper()
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='COMPUTE_RUNTIME')
AND EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2)`)
}
