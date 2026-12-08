package bookdeletion_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func claimCancellation(t *testing.T, f fixture) (*deletion.BookWorker, bookdelete.Lease) {
	t.Helper()

	worker := f.bookWorker(t)
	lease, err := worker.Claim(f.context, testLease)
	if err != nil || lease == nil || lease.Phase != bookdelete.PhaseRequested {
		t.Fatalf("claim cancellation (lease present: %t): %v", lease != nil, err)
	}
	return worker, *lease
}

func TestBookWorkerBeginsCancellationWithoutCreatingEvidence(t *testing.T) {
	f := setupBookWorker(t)
	admit := f.runtimeAdmission(t)
	original, err := admit(f.context, freshBookDelete, 7, 0)
	if err != nil {
		t.Fatal("read original receipt:", err)
	}

	worker, lease := claimCancellation(t, f)
	started, err := worker.BeginCancellation(f.context, lease)
	if err != nil || started.RequestID != lease.RequestID || started.OwnerID != lease.OwnerID || started.BookID != lease.BookID ||
		started.Generation != lease.Generation || started.Token != lease.Token || !started.ExpiresAt.Equal(lease.ExpiresAt) ||
		started.Phase != bookdelete.PhaseCancellingJobs || started.Version != lease.Version+1 {
		t.Fatalf("transition did not preserve the lease and advance the version: %v", err)
	}
	replayed, err := worker.BeginCancellation(f.context, lease)
	if err != nil || replayed.Version != started.Version || replayed.Phase != started.Phase || replayed.Token != started.Token ||
		!replayed.ExpiresAt.Equal(started.ExpiresAt) {
		t.Fatalf("same original lease did not replay the transition: %v", err)
	}

	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("obsolete lease was able to read checkpoints: %v", err)
	}
	checkpoints, err := worker.LoadCheckpoints(f.context, started)
	if err != nil || len(checkpoints) != 0 {
		t.Fatalf("phase entry manufactured checkpoint evidence: %v, %v", checkpoints, err)
	}
	plan, err := worker.PlanNormalization(f.context, started, 1)
	if err != nil || plan.RequestID != started.RequestID || len(plan.Targets) != 1 || plan.Targets[0].RunID != firstRunID {
		t.Fatalf("new phase cannot plan persisted work: %+v, %v", plan, err)
	}

	current, err := admit(f.context, freshBookDelete, 7, 0)
	if err != nil || current.State != bookdelete.PhaseCancellingJobs || current.UpdatedAt.Before(original.UpdatedAt) {
		t.Fatalf("same-key receipt did not expose cancellation: %+v, %v", current, err)
	}
	original.State, original.UpdatedAt = current.State, current.UpdatedAt
	if !reflect.DeepEqual(original, current) {
		t.Fatalf("phase entry changed the original receipt: %+v", current)
	}
}

func TestBookWorkerCancellationRejectsStaleLeaseAndClosedScopes(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		want error
	}{
		{"lease expired", `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second'`,
			bookdelete.ErrLeaseLost},
		{"request deadline passed", `UPDATE trading_deletion_requests
SET requested_at=requested_at-interval '25 hours',revoked_at=revoked_at-interval '25 hours'`,
			bookdelete.ErrExecutionDeadline},
		{"version changed", `UPDATE trading_deletion_requests SET version=version+1`, bookdelete.ErrLeaseLost},
		{"parent blocked", `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1
WHERE id=9223372036854775806`, bookdelete.ErrExecutionControl},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimCancellation(t, f)
			f.exec(t, tc.sql)
			started, err := worker.BeginCancellation(f.context, lease)
			if !errors.Is(err, tc.want) || started != (bookdelete.Lease{}) {
				t.Fatalf("ineligible request yielded a started lease: %v", err)
			}
			assertCancellationPhase(t, f, bookdelete.PhaseRequested)
		})
	}
}

func TestBookWorkerCancellationChecksExpiryAfterWaitingForParent(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimCancellation(t, f)
	err := expireLeaseWhileWaitingForAccount(t, f, func() error {
		_, err := worker.BeginCancellation(f.context, lease)
		return err
	})
	if !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("phase entry passed after the lease expired: %v", err)
	}
	assertCancellationPhase(t, f, bookdelete.PhaseRequested)
}

func TestBookWorkerCancellationRecoversBothUnknownCommitOutcomes(t *testing.T) {
	tests := []struct {
		name  string
		mode  int32
		phase string
	}{
		{"reply hidden after commit", postgres.CommitResponseHidden, bookdelete.PhaseCancellingJobs},
		{"commit not sent", postgres.CommitNotSent, bookdelete.PhaseRequested},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimCancellation(t, f)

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
			partial, err := bindFixture(t, f.context, interrupted).bookWorker(t).BeginCancellation(f.context, lease)
			if !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) || partial != (bookdelete.Lease{}) {
				t.Fatalf("ambiguous transition exposed a lease: %v", err)
			}
			if fault == nil || !fault.Triggered() || fault.Sent() != (tc.mode == postgres.CommitResponseHidden) {
				t.Fatal("requested COMMIT fault was not exercised")
			}

			assertCancellationPhase(t, f, tc.phase)
			started, err := worker.BeginCancellation(f.context, lease)
			if err != nil || started.Version != lease.Version+1 || started.Phase != bookdelete.PhaseCancellingJobs ||
				started.Token != lease.Token || !started.ExpiresAt.Equal(lease.ExpiresAt) {
				t.Fatalf("same lease did not resolve to one committed version: %v", err)
			}
		})
	}
}

func assertCancellationPhase(t *testing.T, f fixture, expected string) {
	t.Helper()

	var phase string
	err := f.db.Other.QueryRow(f.context, `SELECT state FROM trading_deletion_requests WHERE id=$1`, requestID).Scan(&phase)
	if err != nil || phase != expected {
		t.Fatalf("persisted phase: got %q, want %q (%v)", phase, expected, err)
	}
}
