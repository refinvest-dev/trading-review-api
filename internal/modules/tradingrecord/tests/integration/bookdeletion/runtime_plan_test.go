package bookdeletion_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const firstRunID = "00000000-0000-0000-0000-000000000301"
const secondRunID = "00000000-0000-0000-0000-000000000303"

func claimRuntimePlan(t *testing.T, f fixture) (*deletion.BookWorker, bookdelete.Lease) {
	t.Helper()

	worker, lease := claimCancellation(t, f)
	started, err := worker.BeginCancellation(f.context, lease)
	if err != nil {
		t.Fatal("begin cancellation for runtime plan:", err)
	}
	return worker, started
}

func TestBookNormalizationPlanPagesByRunAndPreservesGenerations(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	f.exec(t, `
INSERT INTO trading_normalization_runs
VALUES ($1,101,9223372036854775807,9007199254740993,'00000000-0000-0000-0000-000000000404',NULL,5)`, secondRunID)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("admit Book deletion:", err)
	}
	worker, lease := claimRuntimePlan(t, f)

	first, err := worker.PlanNormalization(f.context, lease, 1)
	want := bookdelete.NormalizationPlan{RequestID: requestID, Generation: 1, ExecuteBefore: lease.ExpiresAt, HasMore: true,
		Targets: []bookdelete.NormalizationTarget{{RunID: firstRunID, SessionID: 101, SourceDeletionGeneration: 2}}}
	if err != nil || !reflect.DeepEqual(first, want) {
		t.Fatalf("wrong first page: %+v, %v", first, err)
	}
	retry, err := worker.PlanNormalization(f.context, lease, 1)
	if err != nil || !reflect.DeepEqual(retry, first) {
		t.Fatalf("same work did not yield the same page: %+v, %v", retry, err)
	}

	// Simulate an already committed finish for the first Run. Planning itself is read-only.
	f.exec(t, `UPDATE trading_deletion_runtime_tasks SET verified_at=clock_timestamp() WHERE request_id=$1 AND run_id=$2`,
		requestID, firstRunID)
	second, err := worker.PlanNormalization(f.context, lease, 1)
	want.HasMore = false
	want.Targets = []bookdelete.NormalizationTarget{{RunID: secondRunID, SessionID: 101, SourceDeletionGeneration: 5}}
	if err != nil || !reflect.DeepEqual(second, want) {
		t.Fatalf("wrong next page for a Run without a Compute job ID: %+v, %v", second, err)
	}
	f.exec(t, `UPDATE trading_deletion_runtime_tasks SET verified_at=clock_timestamp() WHERE request_id=$1`, requestID)
	empty, err := worker.PlanNormalization(f.context, lease, 1)
	if err != nil || empty.RequestID != requestID || empty.HasMore || len(empty.Targets) != 0 {
		t.Fatalf("verified work was planned again: %+v, %v", empty, err)
	}

	checkpoints, err := worker.LoadCheckpoints(f.context, lease)
	if err != nil || len(checkpoints) != 0 {
		t.Fatalf("a plan recorded unexpected component evidence: %v, %v", checkpoints, err)
	}
}

func TestBookNormalizationPlanRejectsUnresolvedControlAndCorruptWork(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		want error
	}{
		{"parent deletion", `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1
WHERE id=9223372036854775806`, bookdelete.ErrExecutionControl},
		{"unbound tombstone", `DELETE FROM trading_deleted_resources WHERE target_id=9223372036854775807`, bookdelete.ErrLeaseLost},
		{"request version moved", `UPDATE trading_deletion_requests SET version=version+1`, bookdelete.ErrLeaseLost},
		{"attempt source generations disagree", `UPDATE trading_deletion_runtime_tasks SET deletion_generation=999
WHERE attempt_token='00000000-0000-0000-0000-000000000403'`, bookdelete.ErrIntegrity},
		{"belongs to another Session", `UPDATE trading_deletion_runtime_tasks SET session_id=102`, bookdelete.ErrIntegrity},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := setupBookWorker(t)
			worker, lease := claimRuntimePlan(t, f)
			f.exec(t, tc.sql)
			plan, err := worker.PlanNormalization(f.context, lease, 10)
			if !errors.Is(err, tc.want) || plan.RequestID != 0 || len(plan.Targets) != 0 {
				t.Fatalf("ineligible work returned a plan: %+v, %v", plan, err)
			}
		})
	}
}

func TestBookNormalizationPlanChecksExpiryAfterWaitingForParent(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	err := expireLeaseWhileWaitingForAccount(t, f, func() error {
		_, err := worker.PlanNormalization(f.context, lease, 1)
		return err
	})
	if !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("planner admitted work after its lease expired: %v", err)
	}
}

func expireLeaseWhileWaitingForAccount(t *testing.T, f fixture, execute func() error) error {
	t.Helper()

	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}

	var holder int32
	var done chan error
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		_ = tx.Rollback(cleanup)
		if done != nil {
			select {
			case <-done:
			case <-cleanup.Done():
				t.Error("Book deletion step did not join")
			}
		}
	}()
	err = tx.QueryRow(f.context, `SELECT pg_backend_pid() FROM trading_accounts WHERE id=$1 FOR UPDATE`, accountID).Scan(&holder)
	if err != nil {
		t.Fatal(err)
	}

	done = make(chan error, 1)
	go func(result chan<- error) {
		result <- execute()
	}(done)
	waitForBlocker(t, f, holder, "")

	// The waiting step has not locked the request. Expiry is later than the
	// step's Tx start time, but has passed by the time it acquires the Account.
	f.exec(t, `UPDATE trading_deletion_requests
SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, requestID)
	if err := tx.Rollback(f.context); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		done = nil
		return err
	case <-f.context.Done():
		t.Fatal("waiting deletion step did not finish")
		return f.context.Err()
	}
}
