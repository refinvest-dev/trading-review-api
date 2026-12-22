package bookdeletion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func (f fixture) rawExecution(t *testing.T) artifactdelete.Execution {
	t.Helper()
	execute, err := recorddeletion.NewRawArtifactExecution(f.db.Pool, f.runner)
	if err != nil {
		t.Fatal(err)
	}

	return execute
}

func (f fixture) admitRawForExecution(t *testing.T) {
	t.Helper()
	if _, err := f.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) claimRaw(t *testing.T, execute artifactdelete.Execution) artifactdelete.Lease {
	t.Helper()
	lease, err := execute.Claim(f.context, time.Minute)
	if err != nil || lease == nil || lease.RequestID != rawRequestID || lease.Token == [16]byte{} {
		t.Fatalf("Raw-only claim: lease present=%t, %v", lease != nil, err)
	}

	return *lease
}

func (f fixture) startRaw(t *testing.T, execute artifactdelete.Execution) artifactdelete.Lease {
	t.Helper()
	lease := f.claimRaw(t, execute)
	started, err := execute.BeginCancellation(f.context, lease)
	if err != nil || started.Phase != artifactdelete.PhaseCancellingJobs || started.Version != lease.Version+1 {
		t.Fatalf("Raw-only cancellation did not start: %+v, %v", started.Phase, err)
	}

	return started
}

func TestRawArtifactExecutionPersistsNormalizationProgressAcrossClaims(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	lease := f.startRaw(t, execute)
	plan, err := execute.PlanNormalization(f.context, lease)
	expected := artifactdelete.NormalizationTarget{
		RequestID: rawRequestID, Generation: 5, SessionID: 101,
		RunID: "00000000-0000-0000-0000-000000000301", SourceGeneration: 2,
	}
	if err != nil || plan.Target == nil || *plan.Target != expected ||
		plan.Unresolved || !plan.ExecuteBefore.Equal(lease.ExpiresAt) {
		t.Fatalf("unexpected Run plan: %+v, %v", plan, err)
	}
	unbound := expected
	unbound.SourceGeneration++
	if err := execute.FinishNormalization(f.context, lease, artifactdelete.NormalizationReceipt{
		Target: unbound, VerifiedAbsentAt: time.Now(),
	}); !errors.Is(err, artifactdelete.ErrNormalizationProof) {
		t.Fatalf("foreign receipt was accepted: %v", err)
	}

	if err := execute.FinishNormalization(f.context, lease, artifactdelete.NormalizationReceipt{
		Target: expected, RetryAfter: 30 * time.Second,
	}); err != nil {
		t.Fatal(err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT next_attempt_at>clock_timestamp() AND execution_lease_token IS NULL AND attempt_count=0
        FROM trading_deletion_requests WHERE id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
	if next, err := execute.Claim(f.context, time.Minute); err != nil || next != nil {
		t.Fatalf("pending request was claimed before due: %v, %v", next != nil, err)
	}

	// Move the queue clock forward for this request. A newly assembled executor
	// uses only the persisted work and never inherits the first lease.
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
	execute = f.rawExecution(t)
	resumed := f.claimRaw(t, execute)
	if resumed.Token == lease.Token || resumed.Phase != artifactdelete.PhaseCancellingJobs {
		t.Fatal("request did not resume in its committed phase with a different token")
	}
	absence := artifactdelete.NormalizationReceipt{Target: expected, VerifiedAbsentAt: time.Now().Add(-time.Hour)}
	if err := execute.FinishNormalization(f.context, lease, absence); !errors.Is(err, artifactdelete.ErrLeaseLost) {
		t.Fatalf("stale worker recorded a receipt: %v", err)
	}
	if err := execute.FinishNormalization(f.context, resumed, absence); err != nil {
		t.Fatal(err)
	}

	reclaimed := f.claimRaw(t, execute)
	if work, err := execute.PlanNormalization(f.context, reclaimed); err != nil || work.Target != nil || work.Unresolved {
		t.Fatalf("verified Run was offered again: %+v, %v", work, err)
	}
	if result, err := execute.VerifyComputeRuntime(f.context, reclaimed); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("checkpoint was not recorded: %v, %v", result, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT count(*)=2 AND bool_and(verified_at IS NOT NULL) FROM trading_deletion_runtime_tasks WHERE request_id=$1)
   AND (SELECT count(*)=1 AND bool_and(component='COMPUTE_RUNTIME') FROM trading_deletion_checkpoints WHERE request_id=$1)
   AND (SELECT execution_lease_token IS NULL AND state='CANCELLING_JOBS' AND attempt_count=0 FROM trading_deletion_requests WHERE id=$1)`,
		rawRequestID)
	last := f.claimRaw(t, execute)
	if result, err := execute.VerifyComputeRuntime(f.context, last); err != nil || result != artifactdelete.CheckpointAlreadyRecorded {
		t.Fatalf("durable checkpoint did not survive a new claim: %v, %v", result, err)
	}
}

func TestRawArtifactExecutionClaimSkipsLockedRowsAndUnsealedRequests(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	holder, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	var id int64
	if err := holder.QueryRow(f.context, `SELECT id FROM trading_deletion_requests WHERE id=$1 FOR UPDATE`, rawRequestID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if lease, err := execute.Claim(f.context, time.Minute); err != nil || lease != nil {
		t.Fatalf("locked request did not skip: lease present=%t, %v", lease != nil, err)
	}
	if err := holder.Commit(f.context); err != nil {
		t.Fatal(err)
	}

	first := f.claimRaw(t, execute)
	if lease, err := execute.Claim(f.context, time.Minute); err != nil || lease != nil {
		t.Fatalf("active lease allows a duplicate claim: lease present=%t, %v", lease != nil, err)
	}
	if _, err := execute.Defer(f.context, first, time.Second); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)
	f.exec(t, `UPDATE trading_raw_artifact_deletion_details SET normalization_inventory_hash=NULL WHERE request_id=$1`, rawRequestID)
	if _, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID); err != nil {
		t.Fatal(err)
	}
	if lease, err := execute.Claim(f.context, time.Minute); err != nil || lease != nil {
		t.Fatalf("unsealed historic request was claimed: lease present=%t, %v", lease != nil, err)
	}
}

func TestRawArtifactExecutionRechecksExpiryAfterAccountControlWait(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	parent, pid := holdAccountControl(t, f)
	// Queue-only claim must not block on the Account control.
	lease := f.claimRaw(t, execute)

	done := make(chan error, 1)
	go func() {
		_, err := execute.BeginCancellation(f.context, lease)
		done <- err
	}()
	waitForBlocker(t, f, pid, "")
	if _, err := parent.Exec(f.context, `
UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, rawRequestID); err != nil {
		t.Fatal(err)
	}
	if err := parent.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, done); !errors.Is(err, artifactdelete.ErrLeaseLost) {
		t.Fatalf("worker kept authority after waiting out its lease: %v", err)
	}

	newLease := f.claimRaw(t, execute)
	if newLease.Phase != artifactdelete.PhaseRequested || newLease.Version != lease.Version || newLease.Token == lease.Token {
		t.Fatal("stale transition changed the request or reused the old token")
	}
}

func TestRawArtifactExecutionFailsAtOriginalDeadlineWithoutErasingWork(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	f.exec(t, `
UPDATE trading_deletion_requests SET requested_at=now()-interval '25 hours',
    revoked_at=now()-interval '25 hours',next_attempt_at=now()+interval '1 hour'
WHERE id=$1`, rawRequestID)
	f.exec(t, `UPDATE trading_deletion_worksets w SET captured_at=(SELECT requested_at FROM trading_deletion_requests WHERE id=$1)
WHERE w.request_id=$1`, rawRequestID)
	execute := f.rawExecution(t)
	lease := f.claimRaw(t, execute)

	if _, err := execute.BeginCancellation(f.context, lease); !errors.Is(err, artifactdelete.ErrExecutionDeadline) {
		t.Fatalf("expired request started work: %v", err)
	}
	result, err := execute.Defer(f.context, lease, time.Minute)
	if err != nil || !result.Failed || result.NextAttemptAt != nil {
		t.Fatalf("deadline did not close the request: %+v, %v", result, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT state='FAILED' AND failure_code='DELETION_PARTIALLY_COMPLETED' AND execution_lease_token IS NULL
        AND artifact_count=1 AND attempt_count=0 FROM trading_deletion_requests WHERE id=$1)
   AND EXISTS(SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1)
   AND EXISTS(SELECT 1 FROM trading_deletion_worksets WHERE request_id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
}

func TestRawArtifactExecutionDistinguishesEmptyFromMissingInventory(t *testing.T) {
	t.Run("workset row omitted during admission", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.exec(t, `
CREATE FUNCTION omit_raw_runtime_task() RETURNS trigger LANGUAGE plpgsql AS $fn$
BEGIN
    RETURN NULL;
END
$fn$;
CREATE TRIGGER omit_raw_runtime_task BEFORE INSERT ON trading_deletion_runtime_tasks
FOR EACH ROW EXECUTE FUNCTION omit_raw_runtime_task()`)
		if _, err := f.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("an incomplete Run set passed admission: %v", err)
		}
		f.assertRawNotAdmitted(t)
	})

	t.Run("sealed empty", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.exec(t, `
UPDATE trading_import_sessions SET status='RECEIVED',active_normalization_run_id=NULL WHERE id=101;
DELETE FROM trading_normalization_attempts WHERE run_id IN (SELECT id FROM trading_normalization_runs WHERE import_session_id=101);
DELETE FROM trading_normalization_dispatches WHERE run_id IN (SELECT id FROM trading_normalization_runs WHERE import_session_id=101);
DELETE FROM trading_normalization_runs WHERE import_session_id=101`)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		lease := f.startRaw(t, execute)
		if result, err := execute.VerifyComputeRuntime(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
			t.Fatalf("sealed empty Run scope was not recognized: %v, %v", result, err)
		}
	})

	t.Run("lost workset rows", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		lease := f.startRaw(t, execute)
		f.exec(t, `
DELETE FROM trading_deletion_runtime_tasks WHERE request_id=$1`, rawRequestID)
		f.exec(t, `DELETE FROM trading_deletion_dispatch_tasks WHERE request_id=$1`, rawRequestID)
		if _, err := execute.VerifyComputeRuntime(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("missing captured rows were treated as verified absence: %v", err)
		}
		f.assertRawCondition(t, `SELECT NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
	})

	t.Run("different captured generation at the same count", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		lease := f.startRaw(t, execute)
		f.exec(t, `UPDATE trading_deletion_runtime_tasks SET deletion_generation=9 WHERE request_id=$1`, rawRequestID)
		if _, err := execute.PlanNormalization(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
			t.Fatalf("mutated Run identity was offered: %v", err)
		}
	})

	t.Run("unresolved legacy input", func(t *testing.T) {
		f := setupRawAdmission(t)
		f.exec(t, `UPDATE trading_normalization_runs SET input_json='{}' WHERE id='00000000-0000-0000-0000-000000000301'`)
		f.admitRawForExecution(t)
		execute := f.rawExecution(t)
		lease := f.startRaw(t, execute)
		plan, err := execute.PlanNormalization(f.context, lease)
		if err != nil || !plan.Unresolved || plan.Target != nil {
			t.Fatalf("unknown input lost its unresolved status: %+v, %v", plan, err)
		}
		if result, err := execute.VerifyComputeRuntime(f.context, lease); err != nil || result != artifactdelete.CheckpointPending {
			t.Fatalf("unknown input allowed a checkpoint: %v, %v", result, err)
		}
	})
}

func TestRawArtifactExecutionRecoversCancellationAfterCommitReplyLoss(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	lease := f.claimRaw(t, execute)
	config := f.db.Pool.Config()
	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	faultDB := f.db
	faultDB.Pool = wire.Pool
	interrupted := bindFixture(t, f.context, faultDB)

	result, err := interrupted.rawExecution(t).BeginCancellation(f.context, lease)
	if !errors.Is(err, artifactdelete.ErrLeaseOutcomeUnknown) || result != (artifactdelete.Lease{}) ||
		fault == nil || !fault.Triggered() || !fault.Sent() || fault.Tag() != "COMMIT" {
		t.Fatalf("lost COMMIT response did not report an unknown transition: %v", err)
	}

	resumed, err := execute.BeginCancellation(f.context, lease)
	if err != nil || resumed.Phase != artifactdelete.PhaseCancellingJobs || resumed.Token != lease.Token ||
		resumed.Version != lease.Version+1 {
		t.Fatalf("same token did not recover the committed transition: %v", err)
	}
}

func TestRawArtifactExecutionRollsBackCheckpointAndLeaseReleaseTogether(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	lease := f.startRaw(t, execute)
	plan, err := execute.PlanNormalization(f.context, lease)
	if err != nil || plan.Target == nil {
		t.Fatalf("expected Normalization target: %v", err)
	}
	if err := execute.FinishNormalization(f.context, lease, artifactdelete.NormalizationReceipt{
		Target: *plan.Target, VerifiedAbsentAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	lease = f.claimRaw(t, execute)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT reject_compute CHECK (component<>'COMPUTE_RUNTIME')`)
	if _, err := execute.VerifyComputeRuntime(f.context, lease); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("checkpoint storage fault was not returned: %v", err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT version=$2 AND execution_lease_token IS NOT NULL FROM trading_deletion_requests WHERE id=$1)
    AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID, lease.Version)

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT reject_compute`)
	if result, err := execute.VerifyComputeRuntime(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("original lease could not retry the checkpoint after rollback: %v, %v", result, err)
	}
}
