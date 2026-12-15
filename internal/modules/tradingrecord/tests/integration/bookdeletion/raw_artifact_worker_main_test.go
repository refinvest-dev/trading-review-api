package bookdeletion_test

import (
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

const rawWorkerRun = "00000000-0000-0000-0000-000000000301"

// rawWorkerCompute answers the one captured Run. interrupt holds the first
// call open so a test can stop the Worker while Compute work is outstanding.
func rawWorkerCompute(t *testing.T, calls *atomic.Int32, interrupt chan struct{}) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Session          string `json:"coreImportSessionId"`
			SourceGeneration int64  `json:"sourceDeletionGeneration"`
			Request          string `json:"deletionRequestId"`
			Generation       int64  `json:"deletionGeneration"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPut ||
			r.URL.Path != "/trading-review/normalization-runs/"+rawWorkerRun+"/deletion" ||
			r.Header.Get("X-Internal-Api-Key") != "local-fixture-key" ||
			payload.Request != strconv.FormatInt(rawRequestID, 10) {
			t.Error("Worker called the wrong Compute capability")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if calls.Add(1) == 1 && interrupt != nil {
			close(interrupt)
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				t.Error("Worker did not cancel the Compute request")
			}
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"coreNormalizationRunId": rawWorkerRun, "coreImportSessionId": payload.Session,
			"sourceDeletionGeneration": payload.SourceGeneration, "deletionRequestId": payload.Request,
			"deletionGeneration": payload.Generation, "state": "ABSENT",
			"verifiedAbsentAt": time.Now().UTC().Format(time.RFC3339Nano), "retryAfterSeconds": nil,
		}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	return server
}

func rawWorkerSettings(t *testing.T, f fixture, core, native string, server *httptest.Server) map[string]string {
	t.Helper()
	cfg := f.db.Pool.Config()
	dsn, err := url.Parse(cfg.ConnString())
	if err != nil {
		t.Fatal("fixture URL unavailable")
	}
	params := dsn.Query()
	params.Set("search_path", cfg.ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = params.Encode()

	cert := filepath.Join(t.TempDir(), "compute.pem")
	encoded := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(cert, encoded, 0600); err != nil {
		t.Fatal(err)
	}

	const prefix = "TRADING_REVIEW_RAW_ARTIFACT_DELETE_"
	return map[string]string{
		"TRADING_REVIEW_DATABASE_URL":    dsn.String(),
		"TRADING_REVIEW_WORKER_MODE":     "raw-artifact-deletion",
		"TRADING_REVIEW_WORKER_ADDR":     "127.0.0.1:0",
		"TRADING_REVIEW_STARTUP_TIMEOUT": "8s",
		"REFINVEST_INTERNAL_API_KEY":     "local-fixture-key",
		prefix + "CORE_RAW_ROOT":         core,
		prefix + "GO_RAW_ROOT":           native,
		prefix + "STORAGE_ID":            sessionCopyStorageID,
		prefix + "CORE_WORKSPACE_ROOT":   filepath.Join(core, "workspaces"),
		prefix + "COMPUTE_ORIGIN":        server.URL,
		prefix + "COMPUTE_CA_FILE":       cert,
		prefix + "POLL_INTERVAL":         "15ms",
		prefix + "COMPUTE_TIMEOUT":       "2s",
		prefix + "TICK_TIMEOUT":          "4s",
		prefix + "LEASE":                 "5s",
	}
}

// waitForRawState polls the retained request row until it reaches want.
func waitForRawState(t *testing.T, f fixture, want string) {
	t.Helper()
	timer := time.NewTicker(40 * time.Millisecond)
	defer timer.Stop()

	var state string
	for {
		select {
		case <-timer.C:
			err := f.db.Other.QueryRow(f.context, `SELECT state FROM trading_deletion_requests WHERE id=$1`, rawRequestID).Scan(&state)
			if err != nil {
				t.Fatal(err)
			}
			if state == want {
				return
			}
			if state == "FAILED" || state == "COMPLETED" {
				t.Fatalf("request ended in %s while waiting for %s", state, want)
			}
		case <-f.context.Done():
			t.Fatalf("Worker did not reach %s, last state %s", want, state)
		}
	}
}

func TestRawArtifactWorkerMainCompletesAndResumes(t *testing.T) {
	for _, name := range []string{"automatic completion", "restart with live lease"} {
		t.Run(name, func(t *testing.T) {
			interruptCompute := name == "restart with live lease"
			f := setupRawAdmission(t)
			f.withKeyColumns(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
			f.admitRawForExecution(t)

			core, native := prepareRawDeleteRoots(t, false)
			original := filepath.Join(core, filepath.FromSlash(rawOriginalKey))
			sibling := filepath.Join(core, "objects", "00000000-0000-4000-8000-0000000002b2")
			writeSessionCopyFile(t, original, "target-fixture")
			writeSessionCopyFile(t, sibling, "fixture")

			var calls atomic.Int32
			var firstCall chan struct{}
			if interruptCompute {
				firstCall = make(chan struct{})
			}
			settings := rawWorkerSettings(t, f, core, native, rawWorkerCompute(t, &calls, firstCall))

			stop := startDeletionWorkerMain(t, f.context, settings)
			if interruptCompute {
				select {
				case <-firstCall:
				case <-f.context.Done():
					t.Fatal("first Worker never claimed Compute work")
				}
				stop()
				f.assertRawCondition(t, `
SELECT state='CANCELLING_JOBS' AND execution_lease_token IS NOT NULL AND attempt_count=0
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)
FROM trading_deletion_requests WHERE id=$1`, rawRequestID)

				stop = startDeletionWorkerMain(t, f.context, settings)
			}

			waitForRawState(t, f, "COMPLETED")
			stop()
			wantCalls := int32(1)
			if interruptCompute {
				wantCalls++
			}
			if calls.Load() != wantCalls {
				t.Fatalf("unexpected Compute call count: %d", calls.Load())
			}

			var components []string
			rows, err := f.db.Other.Query(f.context,
				`SELECT component FROM trading_deletion_checkpoints WHERE request_id=$1 ORDER BY component`, rawRequestID)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var component string
				if err := rows.Scan(&component); err != nil {
					t.Fatal(err)
				}
				components = append(components, component)
			}
			if err := rows.Err(); err != nil || !slices.Equal(components,
				[]string{"COMPUTE_RUNTIME", "RAW_KEYS", "RAW_OBJECTS", "TEMPORARY_COPIES"}) {
				t.Fatalf("unexpected completion evidence: %v, %v", components, err)
			}
			f.assertRawCondition(t, `
SELECT (SELECT state='COMPLETED' AND completed_at IS NOT NULL AND execution_lease_token IS NULL
        FROM trading_deletion_requests WHERE id=$1)
   AND EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND retention_status='DELETED' AND object_key IS NULL
        AND wrapped_dek IS NULL AND import_session_id=101)
   AND EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=203 AND retention_status='ACTIVE')`, rawRequestID)
			if _, err := os.Lstat(original); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("target file was not removed: %v", err)
			}
			requireCopyFile(t, sibling)
		})
	}
}

func TestRawArtifactWorkerMainRecordsTheOriginalDeadlineFailure(t *testing.T) {
	f := setupRawAdmission(t)
	f.admitRawForExecution(t)
	f.exec(t, `
UPDATE trading_deletion_requests SET requested_at=now()-interval '25 hours',
    revoked_at=now()-interval '25 hours',next_attempt_at=now()-interval '1 second'
WHERE id=$1`, rawRequestID)
	f.exec(t, `UPDATE trading_deletion_worksets w SET captured_at=(SELECT requested_at FROM trading_deletion_requests WHERE id=$1)
WHERE w.request_id=$1`, rawRequestID)

	core, native := prepareRawDeleteRoots(t, false)
	var calls atomic.Int32
	settings := rawWorkerSettings(t, f, core, native, rawWorkerCompute(t, &calls, nil))
	stop := startDeletionWorkerMain(t, f.context, settings)

	timer := time.NewTicker(40 * time.Millisecond)
	defer timer.Stop()
	for {
		var state string
		select {
		case <-timer.C:
			if err := f.db.Other.QueryRow(f.context, `SELECT state FROM trading_deletion_requests WHERE id=$1`, rawRequestID).Scan(&state); err != nil {
				t.Fatal(err)
			}
		case <-f.context.Done():
			t.Fatal("Worker did not record the deadline failure")
		}
		if state == "FAILED" {
			break
		}
	}
	stop()

	if calls.Load() != 0 {
		t.Fatalf("an expired request reached Compute: %d calls", calls.Load())
	}
	f.assertRawCondition(t, `
SELECT (SELECT state='FAILED' AND failure_code='DELETION_PARTIALLY_COMPLETED' AND execution_lease_token IS NULL
        FROM trading_deletion_requests WHERE id=$1)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)
   AND EXISTS(SELECT 1 FROM trading_source_artifacts WHERE id=201 AND retention_status='DELETION_PENDING')`, rawRequestID)
}
