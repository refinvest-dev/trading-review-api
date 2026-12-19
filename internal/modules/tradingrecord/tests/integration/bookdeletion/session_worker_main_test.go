package bookdeletion_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The explicit Worker mode runs every step with the real storage effects and a
// TLS Compute endpoint.
func TestSessionDeletionWorkerMainCompletes(t *testing.T) {
	f := sessionWorkerSetup(t)
	locator := "objects/" + rawCopyObjectID
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, locator)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=203`,
		"objects/00000000-0000-4000-8000-000000000203")
	f.admitSession(t)

	bookSettings, original, other := bookWorkerStorage(t, locator)
	// Session 101 has two Runs, created under different generations.
	sourceGenerations := map[string]int{firstRunID: 2, "00000000-0000-0000-0000-000000000303": 3}
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error("failed to read the Compute request")
			return
		}
		runID, _ := strings.CutPrefix(r.URL.Path, "/trading-review/normalization-runs/")
		runID, _ = strings.CutSuffix(runID, "/deletion")
		generation, known := sourceGenerations[runID]
		if r.Method != http.MethodPut || r.Header.Get("X-Internal-Api-Key") != "local-fixture-key" || !known {
			t.Error("worker called the wrong Compute capability")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		calls.Add(1)
		at := time.Now().UTC().Format(time.RFC3339Nano)
		// The receipt names the Session request and the generation it took.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"coreNormalizationRunId": runID, "coreImportSessionId": "101", "sourceDeletionGeneration": generation,
			"deletionRequestId": itoa(admittedSessionID), "deletionGeneration": 5, "state": "ABSENT",
			"verifiedAbsentAt": at, "retryAfterSeconds": nil,
		})
	}))
	t.Cleanup(server.Close)
	bookWorkerRuntimeSettings(t, f, bookSettings, server)

	settings := make(map[string]string, len(bookSettings))
	for key, value := range bookSettings {
		settings[strings.Replace(key, "_BOOK_DELETE_", "_IMPORT_SESSION_DELETE_", 1)] = value
	}
	settings["TRADING_REVIEW_WORKER_MODE"] = "import-session-deletion"

	stop := startDeletionWorkerMain(t, f.context, settings)
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	for f.sessionStop(t) != sessionCompleted {
		select {
		case <-ticker.C:
		case <-f.context.Done():
			t.Fatalf("Worker did not complete the Session: %+v", f.sessionStop(t))
		}
	}
	stop()

	if calls.Load() != int32(len(sourceGenerations)) {
		t.Fatalf("Compute calls: %d", calls.Load())
	}
	for _, path := range original {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("target file was not removed: %v", err)
		}
	}
	requireCopyFile(t, other)
	f.assertRawCondition(t, session101Removed)
	f.assertRawCondition(t, session103Kept)
}
