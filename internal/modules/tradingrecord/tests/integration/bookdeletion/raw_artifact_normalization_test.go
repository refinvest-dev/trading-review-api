package bookdeletion_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

func TestRawArtifactNormalizationUsesBoundComputeReceipts(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	execute := f.rawExecution(t)
	lease := f.startRaw(t, execute)
	const run = "00000000-0000-0000-0000-000000000301"
	const (
		notFound = iota
		conflicting
		wrongBinding
		pending
		expireDuringCall
		absent
	)

	var scenario atomic.Int32
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPut || r.URL.Path != "/trading-review/normalization-runs/"+run+"/deletion" ||
			r.Header.Get("X-Internal-Api-Key") != "fixture-compute-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected Compute request protocol")
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		var payload struct {
			Session          string `json:"coreImportSessionId"`
			SourceGeneration int64  `json:"sourceDeletionGeneration"`
			Request          string `json:"deletionRequestId"`
			Generation       int64  `json:"deletionGeneration"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
			payload.Session != "101" || payload.SourceGeneration != 2 ||
			payload.Request != strconv.FormatInt(rawRequestID, 10) || payload.Generation != 5 {
			t.Errorf("Compute received a different execution binding: %+v, %v", payload, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		// The plan must not hold the request lock across remote I/O.
		var id int64
		if err := f.db.Other.QueryRow(r.Context(),
			`SELECT id FROM trading_deletion_requests WHERE id=$1 FOR UPDATE NOWAIT`, rawRequestID).Scan(&id); err != nil {
			t.Errorf("plan still held the request lock during HTTP: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		selected := scenario.Load()
		switch selected {
		case notFound:
			w.WriteHeader(http.StatusNotFound)
			return
		case conflicting:
			w.WriteHeader(http.StatusConflict)
			return
		case expireDuringCall:
			if _, err := f.db.Other.Exec(r.Context(), `
UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second'
WHERE id=$1`, rawRequestID); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}

		reply := map[string]any{
			"coreNormalizationRunId": run, "coreImportSessionId": payload.Session,
			"sourceDeletionGeneration": payload.SourceGeneration, "deletionRequestId": payload.Request,
			"deletionGeneration": payload.Generation, "state": "ABSENT",
			"verifiedAbsentAt": "2026-12-07T15:04:05Z", "retryAfterSeconds": nil,
		}
		switch selected {
		case wrongBinding:
			reply["deletionGeneration"] = payload.Generation + 1
		case pending:
			reply["state"] = "PENDING"
			reply["verifiedAbsentAt"] = nil
			reply["retryAfterSeconds"] = 30
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	process, closeClient, err := recorddeletion.PrepareRawArtifactNormalization(f.db.Pool, f.runner,
		recorddeletion.NormalizationOptions{
			Origin: server.URL, RootCAs: roots, Timeout: 5 * time.Second,
			Credential: func(context.Context) (string, error) { return "fixture-compute-key", nil },
		})
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()

	for _, tc := range []struct {
		scenario int32
		want     error
	}{
		{notFound, artifactdelete.ErrNormalizationUnavailable},
		{conflicting, artifactdelete.ErrNormalizationConflict},
		{wrongBinding, artifactdelete.ErrNormalizationProof},
	} {
		scenario.Store(tc.scenario)
		result, err := process(f.context, lease)
		if !errors.Is(err, tc.want) || result.Receipt != nil {
			t.Fatalf("response without a matching proof advanced work: %+v, %v", result, err)
		}
	}
	f.assertNoRawComputeProof(t)

	scenario.Store(pending)
	result, err := process(f.context, lease)
	if err != nil || result.Receipt == nil || result.Receipt.RetryAfter != 30*time.Second ||
		!result.Receipt.VerifiedAbsentAt.IsZero() {
		t.Fatalf("PENDING response was not stored as a wait: %+v, %v", result, err)
	}
	f.assertNoRawComputeProof(t)
	f.assertRawCondition(t, `
SELECT next_attempt_at>clock_timestamp() AND attempt_count=0 AND execution_lease_token IS NULL
FROM trading_deletion_requests WHERE id=$1`, rawRequestID)
	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1`, rawRequestID)

	lease = f.claimRaw(t, execute)
	scenario.Store(expireDuringCall)
	if result, err := process(f.context, lease); !errors.Is(err, artifactdelete.ErrLeaseLost) || result.Receipt != nil {
		t.Fatalf("ABSENT was stored by a stale worker: %+v, %v", result, err)
	}
	f.assertNoRawComputeProof(t)

	lease = f.claimRaw(t, execute)
	scenario.Store(absent)
	result, err = process(f.context, lease)
	if err != nil || result.Receipt == nil || result.Receipt.VerifiedAbsentAt.IsZero() {
		t.Fatalf("valid absent reply was not stored: %+v, %v", result, err)
	}
	lease = f.claimRaw(t, execute)
	result, err = process(f.context, lease)
	if err != nil || result.Receipt != nil || result.Checkpoint != artifactdelete.CheckpointRecorded {
		t.Fatalf("persisted receipts did not produce the checkpoint: %+v, %v", result, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT count(*)=2 AND bool_and(verified_at IS NOT NULL) FROM trading_deletion_runtime_tasks WHERE request_id=$1)
    AND (SELECT array_agg(component)=ARRAY['COMPUTE_RUNTIME'] FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
	if calls.Load() != 6 {
		t.Fatalf("unexpected number of Compute requests: %d", calls.Load())
	}
}

func (f fixture) assertNoRawComputeProof(t *testing.T) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, rawRequestID)
}
