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

func TestBookWorkerBeginsPrimaryPurgeAfterBothCheckpoints(t *testing.T) {
	f := temporaryCopiesFixture(t)
	worker, lease := claimRuntimePlan(t, f)

	if started, err := worker.BeginPrimaryPurge(f.context, lease); started != nil || err != nil {
		t.Fatalf("empty evidence did not remain pending: %v", err)
	}
	seedTemporaryCopyProofs(t, f)

	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("could not record runtime evidence: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	if started, err := worker.BeginPrimaryPurge(f.context, lease); started != nil || err != nil {
		t.Fatalf("runtime evidence alone was accepted: %v", err)
	}
	assertCancellationPhase(t, f, bookdelete.PhaseCancellingJobs)

	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("could not record copy evidence: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	started, err := worker.BeginPrimaryPurge(f.context, lease)
	assertPrimaryPurgeLease(t, started, err, lease)

	replayed, err := worker.BeginPrimaryPurge(f.context, lease)
	assertPrimaryPurgeLease(t, replayed, err, lease)
	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("obsolete phase lease could still load checkpoints: %v", err)
	}
	checkpoints, err := worker.LoadCheckpoints(f.context, *started)
	if err != nil || !slices.Equal(checkpoints, []string{"COMPUTE_RUNTIME", "TEMPORARY_COPIES"}) {
		t.Fatalf("entry did not preserve the two checkpoints: %v, %v", checkpoints, err)
	}

	receipt, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil || receipt.State != bookdelete.PhasePurgingPrimary || receipt.CompletedAt != nil {
		t.Fatalf("same-key receipt did not show entry: %v, %v", receipt.State, err)
	}

	var scopeRetained bool
	err = f.db.Other.QueryRow(f.context, `
SELECT EXISTS (SELECT 1 FROM trading_books b WHERE b.id=r.target_id AND b.status='DELETION_PENDING')
   AND EXISTS (SELECT 1 FROM trading_deleted_resources t WHERE t.deletion_request_id=r.id)
   AND EXISTS (SELECT 1 FROM trading_import_sessions s WHERE s.trading_book_id=r.target_id)
FROM trading_deletion_requests r WHERE r.id=$1`, requestID).Scan(&scopeRetained)
	if err != nil || !scopeRetained {
		t.Fatalf("phase entry changed primary scope: %t, %v", scopeRetained, err)
	}
}

func TestBookWorkerPrimaryPurgeRejectsMissingOrCorruptPrerequisites(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want error
	}{
		{"unrelated checkpoint cannot replace runtime", `UPDATE trading_deletion_checkpoints
SET component='RAW_OBJECTS' WHERE component='COMPUTE_RUNTIME'`, nil},
		{"proof precedes request", `UPDATE trading_deletion_checkpoints c SET verified_at=r.requested_at-interval '1 second'
FROM trading_deletion_requests r WHERE c.request_id=r.id AND c.component='COMPUTE_RUNTIME'`, bookdelete.ErrIntegrity},
		{"proof in the future", `UPDATE trading_deletion_checkpoints SET verified_at=clock_timestamp()+interval '1 day'
WHERE component='TEMPORARY_COPIES'`, bookdelete.ErrIntegrity},
		{"nonfinite proof", `UPDATE trading_deletion_checkpoints SET verified_at='-infinity'
WHERE component='TEMPORARY_COPIES'`, bookdelete.ErrIntegrity},
		{"stale version", `UPDATE trading_deletion_requests SET version=version+1`, bookdelete.ErrLeaseLost},
		{"closed parent scope", `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1
WHERE id=9223372036854775806`, bookdelete.ErrExecutionControl},
		{"write failure", `ALTER TABLE trading_deletion_requests ADD CHECK (state<>'PURGING_PRIMARY')`, bookdelete.ErrUnavailable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimRuntimePlan(t, f)
			seedPrimaryPurgeCheckpoints(t, f)
			f.exec(t, tc.sql)

			started, err := worker.BeginPrimaryPurge(f.context, lease)
			if started != nil || !errors.Is(err, tc.want) {
				t.Fatalf("ineligible phase entry returned progress: %v, want %v", err, tc.want)
			}
			assertCancellationPhase(t, f, bookdelete.PhaseCancellingJobs)
		})
	}
}

func TestBookWorkerPrimaryPurgeChecksLeaseAfterWaitingForScope(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	seedPrimaryPurgeCheckpoints(t, f)

	err := expireLeaseWhileWaitingForAccount(t, f, func() error {
		_, err := worker.BeginPrimaryPurge(f.context, lease)
		return err
	})
	if !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("expired lease entered primary purge: %v", err)
	}
	assertCancellationPhase(t, f, bookdelete.PhaseCancellingJobs)
}

func TestBookWorkerPrimaryPurgeRecordsDeadlineFailure(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	seedPrimaryPurgeCheckpoints(t, f)
	f.expireRequestDeadline(t)

	started, err := worker.BeginPrimaryPurge(f.context, lease)
	var failure *bookdelete.ExecutionFailure
	if started != nil || !errors.Is(err, bookdelete.ErrExecutionDeadline) ||
		!errors.As(err, &failure) || !failure.Decision.Terminal {
		t.Fatalf("expired request did not record terminal failure: %v", err)
	}
	assertCancellationPhase(t, f, "FAILED")

	var preserved bool
	err = f.db.Other.QueryRow(f.context, `
SELECT r.version=$2 AND r.execution_lease_token IS NULL AND r.completed_at IS NULL
   AND (SELECT count(*) FROM trading_deletion_checkpoints WHERE request_id=r.id)=2
FROM trading_deletion_requests r WHERE r.id=$1`, requestID, lease.Version+1).Scan(&preserved)
	if err != nil || !preserved {
		t.Fatalf("deadline did not preserve the original evidence: %t, %v", preserved, err)
	}
}

func TestBookWorkerPrimaryPurgeRecoversBothUnknownCommitOutcomes(t *testing.T) {
	cases := []struct {
		name  string
		mode  int32
		phase string
	}{
		{"reply hidden after commit", postgres.CommitResponseHidden, bookdelete.PhasePurgingPrimary},
		{"commit not sent", postgres.CommitNotSent, bookdelete.PhaseCancellingJobs},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimRuntimePlan(t, f)
			seedPrimaryPurgeCheckpoints(t, f)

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
			started, err := bindFixture(t, f.context, interrupted).bookWorker(t).BeginPrimaryPurge(f.context, lease)
			if started != nil || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
				t.Fatalf("ambiguous commit exposed a lease: %v", err)
			}

			sent := tc.mode == postgres.CommitResponseHidden
			if fault == nil || !fault.Triggered() || fault.Sent() != sent || (sent && fault.Tag() != "COMMIT") {
				t.Fatal("requested COMMIT fault was not exercised")
			}
			assertCancellationPhase(t, f, tc.phase)
			started, err = worker.BeginPrimaryPurge(f.context, lease)
			assertPrimaryPurgeLease(t, started, err, lease)
		})
	}
}

func seedPrimaryPurgeCheckpoints(t *testing.T, f fixture) {
	t.Helper()

	f.exec(t, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
SELECT r.id,c.component,r.updated_at FROM trading_deletion_requests r
CROSS JOIN (VALUES ('COMPUTE_RUNTIME'),('TEMPORARY_COPIES')) c(component)
WHERE r.id=$1`, requestID)
}

func reclaimCancellation(t *testing.T, f fixture, worker *deletion.BookWorker) bookdelete.Lease {
	t.Helper()

	lease, err := worker.Claim(f.context, testLease)
	if err != nil || lease == nil || lease.Phase != bookdelete.PhaseCancellingJobs {
		t.Fatalf("could not reclaim cancellation after checkpoint: %v", err)
	}
	return *lease
}

func assertPrimaryPurgeLease(t *testing.T, started *bookdelete.Lease, err error, previous bookdelete.Lease) {
	t.Helper()

	expected := previous
	expected.Phase = bookdelete.PhasePurgingPrimary
	expected.Version++
	if err != nil || started == nil || *started != expected {
		t.Fatalf("primary purge did not advance exactly one phase and version under the same lease: %v", err)
	}
}
