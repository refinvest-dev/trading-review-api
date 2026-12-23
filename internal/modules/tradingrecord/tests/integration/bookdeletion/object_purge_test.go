package bookdeletion_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestBookWorkerBeginsObjectPurgeWithRetainedEvidence(t *testing.T) {
	f, worker, lease := claimObjectPurge(t)
	started, err := worker.BeginObjectPurge(f.context, lease)
	assertObjectPurgeLease(t, started, err, lease)

	replayed, err := worker.BeginObjectPurge(f.context, lease)
	assertObjectPurgeLease(t, replayed, err, lease)
	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("obsolete phase could still load checkpoints: %v", err)
	}
	checkpoints, err := worker.LoadCheckpoints(f.context, *started)
	if err != nil || !slices.Equal(checkpoints, []string{"COMPUTE_RUNTIME", "DERIVED_RESULTS", "PRIMARY_DATA", "TEMPORARY_COPIES"}) {
		t.Fatalf("unexpected persisted evidence: %v, %v", checkpoints, err)
	}

	receipt, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil || receipt.State != bookdelete.PhasePurgingObjects || receipt.CompletedAt != nil {
		t.Fatalf("same-key receipt did not show object entry: %v, %v", receipt.State, err)
	}
	var retained bool
	err = f.db.Other.QueryRow(f.context, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1
        AND artifact_id=201 AND object_key='fixture-raw' AND verified_at IS NULL)
   AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1
        AND target_type='TRADING_BOOK')
   AND EXISTS (SELECT 1 FROM trading_normalization_ack_dispatches
        WHERE run_id=$2 AND status='PENDING' AND disposition='PERSISTED')
   AND EXISTS (SELECT 1 FROM trading_deletion_checkpoints d JOIN trading_deletion_checkpoints p
        ON d.request_id=p.request_id WHERE d.request_id=$1 AND d.component='DERIVED_RESULTS'
            AND p.component='PRIMARY_DATA' AND d.verified_at>=p.verified_at)`, requestID, firstRunID).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("entry changed retained locators or evidence: %t, %v", retained, err)
	}
}

func TestBookWorkerObjectPurgeRejectsInvalidRetainedEvidence(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want error
	}{
		{"no primary checkpoint", `DELETE FROM trading_deletion_checkpoints WHERE component='PRIMARY_DATA'`, bookdelete.ErrIntegrity},
		{"missing Revision task", `DELETE FROM trading_deletion_revision_tasks`, bookdelete.ErrIntegrity},
		{"wrong Session parent", `UPDATE trading_deletion_session_tasks SET account_id=account_id-1`, bookdelete.ErrIntegrity},
		{"unconfirmed Revision files", `UPDATE trading_deletion_revision_tasks SET verified_at=NULL`, bookdelete.ErrIntegrity},
		{"spool proof after copy checkpoint", `UPDATE trading_deletion_worksets SET legacy_copies_verified_at=clock_timestamp()+interval '1 hour'`, bookdelete.ErrIntegrity},
		{"missing copy item", `DELETE FROM trading_deletion_copy_tasks WHERE scope_type='RUN'`, bookdelete.ErrIntegrity},
		{"analysis not covered", `UPDATE trading_analysis_book_deletion_worksets SET run_count=1`, bookdelete.ErrIntegrity},
		{"lost Book tombstone", `DELETE FROM trading_deleted_resources WHERE target_type='TRADING_BOOK'`, bookdelete.ErrLeaseLost},
		{"phase update failure", `ALTER TABLE trading_deletion_requests ADD CHECK (state<>'PURGING_OBJECTS')`, bookdelete.ErrUnavailable},
		{"derived checkpoint failure", `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'DERIVED_RESULTS')`, bookdelete.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := claimObjectPurge(t)
			f.exec(t, tc.sql)

			started, err := worker.BeginObjectPurge(f.context, lease)
			if started != nil || !errors.Is(err, tc.want) {
				t.Fatalf("invalid retained evidence yielded progress: %v, want %v", err, tc.want)
			}
			assertCancellationPhase(t, f, bookdelete.PhasePurgingPrimary)
			requireNoDerivedCheckpoint(t, f)
		})
	}
}

func TestBookWorkerObjectPurgeDeadlineUsesRetainedControl(t *testing.T) {
	f, worker, lease := claimObjectPurge(t)
	f.expireRequestDeadline(t)

	started, err := worker.BeginObjectPurge(f.context, lease)
	var failure *bookdelete.ExecutionFailure
	if started != nil || !errors.Is(err, bookdelete.ErrExecutionDeadline) ||
		!errors.As(err, &failure) || !failure.Decision.Terminal {
		t.Fatalf("expired request did not record terminal failure after primary purge: %v", err)
	}
	assertCancellationPhase(t, f, "FAILED")
	requireNoDerivedCheckpoint(t, f)

	receipt, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil || receipt.State != "FAILED" || receipt.FailureCode == nil ||
		*receipt.FailureCode != "DELETION_PARTIALLY_COMPLETED" ||
		!slices.Contains(receipt.VerifiedComponents, "PRIMARY_DATA") {
		t.Fatalf("retained receipt lost committed progress: %v, %v", receipt.State, err)
	}
}

func TestBookWorkerObjectPurgeRecoversAmbiguousCommit(t *testing.T) {
	cases := []struct {
		name  string
		mode  int32
		phase string
	}{
		{"reply hidden after commit", postgres.CommitResponseHidden, bookdelete.PhasePurgingObjects},
		{"commit not sent", postgres.CommitNotSent, bookdelete.PhasePurgingPrimary},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := claimObjectPurge(t)

			var wire *postgres.CommitWire
			var fault *postgres.CommitFaultConn
			config := f.db.Pool.Config()
			config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && fault == nil {
					fault = wire.Arm(tc.mode, nil)
				}
			})
			wire = postgres.OpenCommitWire(t, f.context, config)
			interrupted := f.db
			interrupted.Pool = wire.Pool

			started, err := bindFixture(t, f.context, interrupted).bookWorker(t).BeginObjectPurge(f.context, lease)
			if started != nil || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
				t.Fatalf("ambiguous commit exposed object phase: %v", err)
			}
			sent := tc.mode == postgres.CommitResponseHidden
			if fault == nil || !fault.Triggered() || fault.Sent() != sent || (sent && fault.Tag() != "COMMIT") {
				t.Fatal("requested COMMIT fault was not exercised")
			}

			assertCancellationPhase(t, f, tc.phase)
			started, err = worker.BeginObjectPurge(f.context, lease)
			assertObjectPurgeLease(t, started, err, lease)
		})
	}
}

func TestBookWorkerObjectPurgeChecksLeaseAfterRequestLock(t *testing.T) {
	f, worker, lease := claimObjectPurge(t)
	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.context) }()

	var holder int32
	err = tx.QueryRow(f.context, `SELECT pg_backend_pid() FROM trading_deletion_requests
WHERE id=$1 FOR UPDATE`, requestID).Scan(&holder)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := worker.BeginObjectPurge(f.context, lease)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")
	_, err = tx.Exec(f.context, `UPDATE trading_deletion_requests
SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, requestID)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(f.context); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if !errors.Is(err, bookdelete.ErrLeaseLost) {
			t.Fatalf("expired lease entered object purge: %v", err)
		}
	case <-f.context.Done():
		t.Fatal("phase transition did not return after request lock release")
	}
	assertCancellationPhase(t, f, bookdelete.PhasePurgingPrimary)
	requireNoDerivedCheckpoint(t, f)
}

func claimObjectPurge(t *testing.T) (fixture, *deletion.BookWorker, bookdelete.Lease) {
	t.Helper()

	f, worker, lease := setupPrimaryData(t)
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("prepare primary evidence: %v, %v", result, err)
	}
	claimed, err := worker.Claim(f.context, testLease)
	if err != nil || claimed == nil || claimed.Phase != bookdelete.PhasePurgingPrimary {
		t.Fatalf("claim after primary purge: %v", err)
	}

	return f, worker, *claimed
}

func assertObjectPurgeLease(t *testing.T, started *bookdelete.Lease, err error, previous bookdelete.Lease) {
	t.Helper()

	expected := previous
	expected.Phase = bookdelete.PhasePurgingObjects
	expected.Version++
	if err != nil || started == nil || *started != expected {
		t.Fatalf("object purge did not advance one phase and version under the same lease: %v", err)
	}
}

func requireNoDerivedCheckpoint(t *testing.T, f fixture) {
	t.Helper()

	var exists bool
	err := f.db.Other.QueryRow(f.context, `SELECT EXISTS (
SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='DERIVED_RESULTS')`, requestID).Scan(&exists)
	if err != nil || exists {
		t.Fatalf("unexpected derived proof: %t, %v", exists, err)
	}
}
