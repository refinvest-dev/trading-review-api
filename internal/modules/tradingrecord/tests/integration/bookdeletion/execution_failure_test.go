package bookdeletion_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestBookNormalizationWorkerBacksOffAndFailsOnFifthDependencyError(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	var calls atomic.Int32
	run := prepareNormalization(t, f, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	for attempt, delay := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 0} {
		result, err := run(f.context, lease)
		terminal := delay == 0
		assertPersistedFailure(t, result, err, bookdelete.ErrNormalizationUnavailable, terminal, delay)
		f.assertFailureSchedule(t, lease.Version+1, attempt+1, terminal, delay)

		next, err := worker.Claim(f.context, testLease)
		if err != nil || next != nil {
			t.Fatalf("backoff or terminal row could be claimed: %v", err)
		}
		if terminal {
			break
		}

		f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, requestID)
		next, err = worker.Claim(f.context, testLease)
		if err != nil || next == nil || next.Version != lease.Version+1 || next.Token == lease.Token {
			t.Fatalf("retry did not get a fresh claim: %v", err)
		}
		lease = *next
	}
	if calls.Load() != 5 {
		t.Fatalf("expected five Compute requests, got %d", calls.Load())
	}
}

func TestBookWorkerExpiresRequestedBookEvenWhenNextAttemptIsLater(t *testing.T) {
	f := setupBookWorker(t)
	original, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil {
		t.Fatal("read original receipt:", err)
	}
	f.expireRequestDeadline(t)
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='infinity',attempt_count=2 WHERE id=$1`, requestID)
	worker, lease := claimCancellation(t, f)
	started, err := worker.BeginCancellation(f.context, lease)
	if started != (bookdelete.Lease{}) {
		t.Fatal("overdue command yielded a cancellation lease")
	}
	assertPersistedFailure(t, bookdelete.NormalizationResult{}, err, bookdelete.ErrExecutionDeadline, true, 0)
	f.assertFailureSchedule(t, lease.Version+1, 2, true, 0)

	retained, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil || retained.ID != original.ID || retained.State != "FAILED" || retained.Generation != original.Generation ||
		!reflect.DeepEqual(retained.Affected, original.Affected) || retained.FailureCode == nil ||
		*retained.FailureCode != "DELETION_PARTIALLY_COMPLETED" || retained.CompletedAt != nil {
		t.Fatalf("expired deletion receipt was not retained: %+v, %v", retained, err)
	}
}

func TestBookNormalizationWorkerExpiresInsteadOfRecordingLateAbsence(t *testing.T) {
	f := setupBookWorker(t)
	_, lease := claimRuntimePlan(t, f)
	var calls atomic.Int32
	run := prepareNormalization(t, f, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, err := f.db.Other.Exec(r.Context(), expireRequestSQL, requestID)
		if err != nil {
			t.Error("fixture could not cross the deadline")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		verifiedAt := "2026-12-07T15:04:05Z"
		runtimeReply(w, "ABSENT", &verifiedAt, nil)
	})
	result, err := run(f.context, lease)
	assertPersistedFailure(t, result, err, bookdelete.ErrExecutionDeadline, true, 0)
	f.assertFailureSchedule(t, lease.Version+1, 0, true, 0)
	if calls.Load() != 1 {
		t.Fatal("the fixture did not return one late ABSENT response")
	}
}

func TestBookNormalizationWorkerDoesNotCountCallerCancellation(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	ctx, cancel := context.WithCancel(f.context)
	defer cancel()

	result, err := worker.ProcessNormalization(ctx, lease, func(call context.Context, _ bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
		cancel()
		return bookdelete.NormalizationResult{}, call.Err()
	})
	if !errors.Is(err, context.Canceled) || result.Valid() {
		t.Fatalf("caller cancellation yielded progress: %+v, %v", result, err)
	}
	assertNormalizationProgress(t, f, lease.Version, 0, false)
}

func TestBookNormalizationWorkerCapsPendingScheduleAtDeadline(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)
	f.exec(t, `
UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '23 hours 59 minutes 30 seconds'
WHERE id=$1`, requestID)
	pending, err := worker.ProcessNormalization(f.context, lease, func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
		return bookdelete.NormalizationResult{RetryAfter: time.Minute}, nil
	})
	if err != nil || pending.RetryAfter != time.Minute {
		t.Fatalf("pending result was not accepted: %+v, %v", pending, err)
	}

	var dueAtDeadline bool
	err = f.db.Other.QueryRow(f.context, `
SELECT next_attempt_at=requested_at+interval '24 hours'
FROM trading_deletion_requests WHERE id=$1`, requestID).Scan(&dueAtDeadline)
	if err != nil || !dueAtDeadline {
		t.Fatalf("pending retry was scheduled past the deadline: %t, %v", dueAtDeadline, err)
	}

	f.expireRequestDeadline(t)
	expired, err := worker.Claim(f.context, testLease)
	if err != nil || expired == nil {
		t.Fatalf("could not reclaim request at its overdue deadline: %v", err)
	}
	result, err := worker.ProcessNormalization(f.context, *expired, func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
		t.Fatal("overdue request invoked Compute")
		return bookdelete.NormalizationResult{}, nil
	})
	assertPersistedFailure(t, result, err, bookdelete.ErrExecutionDeadline, true, 0)
	f.assertFailureSchedule(t, expired.Version+1, 0, true, 0)
}

const expireRequestSQL = `
UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '25 hours',
    revoked_at=clock_timestamp()-interval '25 hours'
WHERE id=$1`

func (f fixture) expireRequestDeadline(t *testing.T) {
	t.Helper()
	f.exec(t, expireRequestSQL, requestID)
}

func assertPersistedFailure(
	t *testing.T, result bookdelete.NormalizationResult, err, cause error, terminal bool, delay time.Duration,
) {
	t.Helper()
	var failure *bookdelete.ExecutionFailure
	if result.Valid() || !errors.As(err, &failure) || !errors.Is(err, cause) ||
		failure.Decision.Terminal != terminal || failure.Decision.RetryAfter != delay {
		t.Fatalf("unexpected durable failure: %+v, %v, want terminal=%t delay=%v", result, err, terminal, delay)
	}
}

func (f fixture) assertFailureSchedule(t *testing.T, version int64, attempts int, terminal bool, delay time.Duration) {
	t.Helper()
	var correct bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (r.state='FAILED')=$4 AND r.version=$2 AND r.attempt_count=$3
    AND r.failure_code='DELETION_PARTIALLY_COMPLETED' AND r.completed_at IS NULL
    AND r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL
    AND CASE WHEN $4 THEN r.next_attempt_at='infinity'
         ELSE EXTRACT(epoch FROM r.next_attempt_at-r.updated_at)=$5 END
    AND EXISTS (SELECT 1 FROM trading_books b WHERE b.id=r.target_id AND b.status='DELETION_PENDING')
    AND EXISTS (SELECT 1 FROM trading_deleted_resources d WHERE d.deletion_request_id=r.id)
    AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks t WHERE t.request_id=r.id AND t.verified_at IS NOT NULL)
    AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints c WHERE c.request_id=r.id)
FROM trading_deletion_requests r WHERE r.id=$1`, requestID, version, attempts, terminal, int(delay/time.Second)).Scan(&correct)
	if err != nil || !correct {
		t.Fatalf("failure schedule or original Book scope is inconsistent: %v, %v", correct, err)
	}
}
