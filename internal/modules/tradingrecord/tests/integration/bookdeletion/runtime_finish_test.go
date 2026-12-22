package bookdeletion_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

type runNormalization func(context.Context, bookdelete.Lease) (bookdelete.NormalizationResult, error)

func prepareNormalization(t *testing.T, f fixture, handler http.HandlerFunc) runNormalization {
	t.Helper()

	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	run, closeClient, err := bootstrap.PrepareBookNormalizationWorker(f.db.Pool, f.runner, recorddeletion.NormalizationOptions{
		Origin: server.URL, RootCAs: roots, Timeout: 3 * time.Second,
		Credential: func(context.Context) (string, error) { return "local-fixture-key", nil },
	})
	if err != nil {
		t.Fatal("prepare normalization worker:", err)
	}
	t.Cleanup(closeClient)
	return run
}

func runtimeReply(w http.ResponseWriter, state string, verifiedAt *string, retryAfter *int) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"coreNormalizationRunId": firstRunID, "coreImportSessionId": "101", "sourceDeletionGeneration": 2,
		"deletionRequestId": "9223372036854775805", "deletionGeneration": 1, "state": state,
		"verifiedAbsentAt": verifiedAt, "retryAfterSeconds": retryAfter,
	})
}

func TestBookNormalizationWorkerSchedulesPendingAndPersistsRunAbsence(t *testing.T) {
	f := setupBookWorker(t)
	worker, lease := claimRuntimePlan(t, f)

	var calls atomic.Int32
	run := prepareNormalization(t, f, func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil || r.Method != http.MethodPut || r.URL.Path != "/trading-review/normalization-runs/"+firstRunID+"/deletion" ||
			r.Header.Get("X-Internal-Api-Key") != "local-fixture-key" || len(payload) != 4 ||
			payload["coreImportSessionId"] != "101" || payload["sourceDeletionGeneration"] != float64(2) ||
			payload["deletionRequestId"] != "9223372036854775805" || payload["deletionGeneration"] != float64(1) {
			t.Error("Compute received the wrong deletion identity")
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		// PostgreSQL can take the same parent lock while the HTTP request is in flight.
		tx, err := f.db.Other.Begin(r.Context())
		if err != nil {
			t.Error("could not open lock observation transaction")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		if _, err := tx.Exec(r.Context(), `SELECT id FROM trading_accounts WHERE id=$1 FOR UPDATE NOWAIT`, accountID); err != nil {
			t.Error("Compute call held the parent lock")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if calls.Add(1) == 1 {
			delay := 60
			runtimeReply(w, "PENDING", nil, &delay)
			return
		}
		verifiedAt := "2026-12-07T15:04:05Z"
		runtimeReply(w, "ABSENT", &verifiedAt, nil)
	})

	pending, err := run(f.context, lease)
	if err != nil || pending.RetryAfter != time.Minute || !pending.VerifiedAbsentAt.IsZero() {
		t.Fatalf("pending receipt did not schedule retry: %+v, %v", pending, err)
	}
	assertNormalizationProgress(t, f, lease.Version+1, 0, true)
	if repeated, err := worker.Claim(f.context, testLease); err != nil || repeated != nil {
		t.Fatalf("pending work was claimable before its due time: %v", err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, requestID)
	retry, err := worker.Claim(f.context, testLease)
	if err != nil || retry == nil || retry.Phase != bookdelete.PhaseCancellingJobs {
		t.Fatalf("pending work could not be claimed again: %v", err)
	}

	absent, err := run(f.context, *retry)
	if err != nil || absent.VerifiedAbsentAt.IsZero() || absent.RetryAfter != 0 {
		t.Fatalf("confirmed absence was not recorded: %+v, %v", absent, err)
	}
	assertNormalizationProgress(t, f, retry.Version+1, 2, true)
	completedPage, err := worker.Claim(f.context, testLease)
	if err != nil || completedPage == nil {
		t.Fatalf("could not recheck the saved progress: %v", err)
	}
	if result, err := run(f.context, *completedPage); err != nil || result.Valid() {
		t.Fatalf("verified Run was scheduled again: %+v, %v", result, err)
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected Compute call count: %d", calls.Load())
	}
}

func TestBookNormalizationWorkerRejectsStaleOrUncommittedProof(t *testing.T) {
	tests := []struct {
		name      string
		expire    bool
		finishErr error
	}{
		{"lease expires during HTTP", true, bookdelete.ErrLeaseLost},
		{"attempt write rolls back lease update", false, bookdelete.ErrUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := setupBookWorker(t)
			_, lease := claimRuntimePlan(t, f)
			if !test.expire {
				f.exec(t, `ALTER TABLE trading_deletion_runtime_tasks ADD CHECK (verified_at IS NULL)`)
			}
			run := prepareNormalization(t, f, func(w http.ResponseWriter, r *http.Request) {
				if test.expire {
					_, err := f.db.Other.Exec(r.Context(), `UPDATE trading_deletion_requests
SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, requestID)
					if err != nil {
						t.Error("could not expire the original lease")
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
				}
				verifiedAt := "2026-12-07T15:04:05Z"
				runtimeReply(w, "ABSENT", &verifiedAt, nil)
			})
			if result, err := run(f.context, lease); !errors.Is(err, test.finishErr) || result.Valid() {
				t.Fatalf("uncommitted proof escaped: %+v, %v", result, err)
			}
			assertNormalizationProgress(t, f, lease.Version, 0, false)
		})
	}
}

func assertNormalizationProgress(t *testing.T, f fixture, version, verified int64, released bool) {
	t.Helper()

	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT state='CANCELLING_JOBS' AND version=$2 AND attempt_count=0 AND failure_code IS NULL
    AND (execution_lease_token IS NULL AND execution_lease_expires_at IS NULL)=$4
    FROM trading_deletion_requests WHERE id=$1)
    AND (SELECT count(*)=$3 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
    AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`,
		requestID, version, verified, released).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected persisted progress: %t, %v", exact, err)
	}
}
