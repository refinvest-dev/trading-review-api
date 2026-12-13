package bookdeletion_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountPrimaryPurgeRequiresBothCheckpointsAndResumes(t *testing.T) {
	f := accountCopyFixture(t)
	worker, lease := startAccountNormalization(t, f)
	requirePrimaryEntryPending(t, f, worker, lease)

	seedAccountRuntimeProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("record Compute checkpoint: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	requirePrimaryEntryPending(t, f, worker, lease)

	lease = recordAccountCopyCheckpoint(t, f, worker, lease)
	started := requireAccountPrimaryEntry(t, f, worker, lease)
	if started.Phase != accountdelete.PhasePurgingPrimary || started.Version != lease.Version+1 ||
		started.Token != lease.Token || !started.ExpiresAt.Equal(lease.ExpiresAt) {
		t.Fatalf("primary entry did not preserve the token and expiry at the next version")
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='PURGING_PRIMARY')
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING' AND deletion_generation=1)
AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_id=$2)
AND (SELECT count(*)=2 FROM trading_deletion_checkpoints WHERE request_id=$1
    AND component IN ('COMPUTE_RUNTIME','TEMPORARY_COPIES'))
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`)

	if replay := requireAccountPrimaryEntry(t, f, worker, lease); replay != started {
		t.Fatal("same-token replay changed the advanced version")
	}
	if _, err := worker.Plan(f.context, started, 0, 1); !errors.Is(err, accountdelete.ErrInvalidArgument) {
		t.Fatalf("primary lease could enter cancellation planning: %v", err)
	}

	f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, accountRequestID)
	resumed := f.claimAccount(t, worker)
	if resumed.Phase != started.Phase || resumed.Version != started.Version || resumed.Token == started.Token {
		t.Fatal("reclaim did not recover the primary phase under a fresh token")
	}
	if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil || !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("superseded token recovered the new claim: %v", err)
	}
	if current := requireAccountPrimaryEntry(t, f, worker, resumed); current != resumed {
		t.Fatal("resuming primary phase changed the active claim")
	}
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='COMPUTE_RUNTIME'`, accountRequestID)
	if result, err := worker.BeginPrimaryPurge(f.context, resumed); result != nil || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("primary replay accepted a missing checkpoint: %v", err)
	}
}

func TestAccountPrimaryPurgeRechecksRecordedEvidence(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"future checkpoint", `UPDATE trading_deletion_checkpoints SET verified_at=clock_timestamp()+interval '1 day'
WHERE component='TEMPORARY_COPIES'`},
		{"lost dispatch", "DELETE FROM trading_deletion_dispatch_tasks"},
		{"late upload", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareAccountPrimaryEntry(t)
			if tc.sql != "" {
				f.exec(t, tc.sql)
			} else {
				insertSessionCopyCandidate(t, f, "objects/late-after-checkpoint")
			}
			if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil ||
				!errors.Is(err, accountdelete.ErrIntegrity) {
				t.Fatalf("invalidated evidence authorized primary entry: %v", err)
			}
			f.requireCancellingAccount(t)
		})
	}
}

func TestAccountPrimaryPurgeRechecksIndependentBookReceipt(t *testing.T) {
	f, worker, lease, bookID := prepareAccountDependency(t)
	if _, err := worker.VerifyBookDependency(f.context, lease, bookID); err != nil {
		t.Fatal(err)
	}
	if result, err := worker.CheckLegacyResultSpool(f.context, lease, absentLegacySpool); err != nil || result != bookdelete.CopyAbsent {
		t.Fatalf("record shared spool: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("record Compute checkpoint: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); err != nil || result != bookdelete.TemporaryCopiesRecorded {
		t.Fatalf("record copy checkpoint: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)

	f.exec(t, `UPDATE trading_deletion_requests SET version=version+1 WHERE id=$1`, requestID)
	if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("stale independent receipt authorized primary entry: %v", err)
	}
	f.requireCancellingAccount(t)
}

func TestAccountPrimaryPurgePreservesStateOnWriteFailureAndLeaseExpiry(t *testing.T) {
	f, worker, lease := prepareAccountPrimaryEntry(t)
	f.exec(t, `ALTER TABLE trading_deletion_requests ADD CONSTRAINT fixture_denies_primary
CHECK (state<>'PURGING_PRIMARY')`)
	if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil || !errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed state write exposed an advanced lease: %v", err)
	}
	f.requireCancellingAccount(t)

	f.exec(t, `ALTER TABLE trading_deletion_requests DROP CONSTRAINT fixture_denies_primary`)
	control, holder := holdAccountControl(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := worker.BeginPrimaryPurge(f.context, lease)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")
	f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, accountRequestID)
	if err := control.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, done); !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("lease expiry while waiting for Account was ignored: %v", err)
	}
	f.requireCancellingAccount(t)
}

func TestAccountPrimaryPurgeHonorsOriginalRequestDeadline(t *testing.T) {
	f, worker, lease := prepareAccountPrimaryEntry(t)
	f.exec(t, `
WITH expired AS (
    UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '25 hours' WHERE id=$1
    RETURNING id,requested_at
)
UPDATE trading_deletion_worksets w SET captured_at=expired.requested_at FROM expired WHERE w.request_id=expired.id`, accountRequestID)
	if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil ||
		!errors.Is(err, accountdelete.ErrExecutionDeadline) {
		t.Fatalf("expired Account request entered primary purge: %v", err)
	}
	f.requireCancellingAccount(t)
	if result, err := worker.Defer(f.context, lease, time.Second); err != nil || !result.Failed {
		t.Fatalf("existing deadline closure did not fail the request: %+v, %v", result, err)
	}
}

func TestAccountPrimaryPurgeRecoversUnknownCommitWithSameToken(t *testing.T) {
	f, worker, lease := prepareAccountPrimaryEntry(t)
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

	result, err := bindFixture(t, f.context, interrupted).accountWorker(t).BeginPrimaryPurge(f.context, lease)
	if result != nil || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("unknown commit exposed a confirmed lease: %v", err)
	}
	stale := lease
	stale.Version--
	if result, err := worker.BeginPrimaryPurge(f.context, stale); result != nil || !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("replay accepted a version older than the preceding version: %v", err)
	}
	recovered := requireAccountPrimaryEntry(t, f, worker, lease)
	if recovered.Version != lease.Version+1 || recovered.Token != lease.Token || recovered.Phase != accountdelete.PhasePurgingPrimary {
		t.Fatal("retry did not recover exactly the committed primary transition")
	}
}

func prepareAccountPrimaryEntry(t *testing.T) (fixture, *deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	f := accountCopyFixture(t)
	worker, lease := startAccountNormalization(t, f)
	seedAccountRuntimeProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("record Compute checkpoint: %v, %v", result, err)
	}
	return f, worker, recordAccountCopyCheckpoint(t, f, worker, f.claimAccount(t, worker))
}

func recordAccountCopyCheckpoint(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) accountdelete.Lease {
	t.Helper()
	f.exec(t, `
UPDATE trading_deletion_copy_tasks t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE t.request_id=r.id;
UPDATE trading_deletion_revision_tasks t SET verified_at=r.updated_at FROM trading_deletion_requests r WHERE t.request_id=r.id;
UPDATE trading_deletion_worksets SET legacy_copies_verified_at=captured_at`)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); err != nil || result != bookdelete.TemporaryCopiesRecorded {
		t.Fatalf("record temporary copy checkpoint: %v, %v", result, err)
	}
	return f.claimAccount(t, worker)
}

func requirePrimaryEntryPending(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) {
	t.Helper()
	if result, err := worker.BeginPrimaryPurge(f.context, lease); result != nil || err != nil {
		t.Fatalf("primary entry did not wait for both checkpoints: %v", err)
	}
	f.requireCancellingAccount(t)
}

func requireAccountPrimaryEntry(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) accountdelete.Lease {
	t.Helper()
	result, err := worker.BeginPrimaryPurge(f.context, lease)
	if err != nil || result == nil {
		t.Fatalf("primary entry did not return a confirmed lease: %v", err)
	}
	return *result
}

func (f fixture) requireCancellingAccount(t *testing.T) {
	t.Helper()
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='CANCELLING_JOBS' AND execution_lease_token IS NOT NULL)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`)
}
