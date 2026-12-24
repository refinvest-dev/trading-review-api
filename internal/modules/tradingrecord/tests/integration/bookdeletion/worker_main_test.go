package bookdeletion_test

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

func TestBookDeletionWorkerMainCompletesAndResumes(t *testing.T) {
	for _, name := range []string{"automatic completion", "restart with live lease", "restart after checkpoint"} {
		t.Run(name, func(t *testing.T) {
			interruptCompute := name == "restart with live lease"
			f := setupRunInventory(t)
			f.installRunInventory(t, "reprocessing.sql")
			f.installRunInventory(t, "analysis.sql")
			addSessionCopyJournal(t, f)
			f.exec(t, primaryDataFixture)
			locator := "objects/" + rawCopyObjectID
			f.exec(t, "UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201", locator)
			f.exec(t, `
CREATE FUNCTION acknowledge_after_primary() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE trading_normalization_ack_dispatches
    SET status='ACKNOWLEDGED' WHERE run_id='`+firstRunID+`' AND status='PENDING';
    RETURN NEW;
END;
$$;
CREATE TRIGGER acknowledge_after_primary AFTER INSERT ON trading_deletion_checkpoints
FOR EACH ROW WHEN (NEW.component='PRIMARY_DATA') EXECUTE FUNCTION acknowledge_after_primary();`)
			if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
				t.Fatal(err)
			}

			settings, original, other := bookWorkerStorage(t, locator)
			var spool string
			if name == "restart after checkpoint" {
				spool = filepath.Join(settings["TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS"], coreSpool, "payload-123.spool")
				writeSessionCopyFile(t, spool, "fixture")
			}
			var calls atomic.Int32
			firstCall := make(chan struct{})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Error("failed to read the Compute request")
					return
				}
				if r.Method != http.MethodPut || r.Header.Get("X-Internal-Api-Key") != "local-fixture-key" ||
					r.URL.Path != "/trading-review/normalization-runs/"+firstRunID+"/deletion" {
					t.Error("worker called the wrong Compute capability")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if calls.Add(1) == 1 && interruptCompute {
					close(firstCall)
					select {
					case <-r.Context().Done():
					case <-time.After(5 * time.Second):
						t.Error("Worker did not cancel the Compute request")
					}
					return
				}

				at := time.Now().UTC().Format(time.RFC3339Nano)
				runtimeReply(w, "ABSENT", &at, nil)
			}))
			t.Cleanup(server.Close)
			bookWorkerRuntimeSettings(t, f, settings, server)

			stop := startDeletionWorkerMain(t, f.context, settings)
			if interruptCompute {
				select {
				case <-firstCall:
				case <-f.context.Done():
					t.Fatal("first Worker never claimed Compute work")
				}
				stop()
				var retained bool
				err := f.db.Other.QueryRow(f.context, `
SELECT state='CANCELLING_JOBS' AND execution_lease_token IS NOT NULL AND attempt_count=0
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)
FROM trading_deletion_requests WHERE id=$1`, requestID).Scan(&retained)
				if err != nil || !retained {
					t.Fatalf("shutdown changed unconfirmed evidence: %t, %v", retained, err)
				}

				stop = startDeletionWorkerMain(t, f.context, settings)
			}
			if spool != "" {
				waitForBookReceipt(t, f, func(receipt *bookdelete.Receipt) bool {
					return slices.Contains(receipt.VerifiedComponents, "COMPUTE_RUNTIME")
				})
				stop()
				if err := os.Remove(spool); err != nil {
					t.Fatal(err)
				}
				stop = startDeletionWorkerMain(t, f.context, settings)
			}

			receipt := waitForBookReceipt(t, f, func(receipt *bookdelete.Receipt) bool {
				return receipt.State == "COMPLETED"
			})
			stop()
			wantCalls := int32(1)
			if interruptCompute {
				wantCalls++
			}
			if receipt.ID != requestID || receipt.CompletedAt == nil || calls.Load() != wantCalls ||
				!slices.Equal(receipt.VerifiedComponents, []string{
					"COMPUTE_RUNTIME", "DERIVED_RESULTS", "PRIMARY_DATA", "RAW_KEYS", "RAW_OBJECTS", "TEMPORARY_COPIES",
				}) {
				t.Fatalf("unexpected completion evidence or Compute call count: %+v, %d", receipt, calls.Load())
			}
			for _, path := range original {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("target file was not removed: %v", err)
				}
			}
			requireCopyFile(t, other)
		})
	}
}

func bookWorkerStorage(t *testing.T, locator string) (map[string]string, []string, string) {
	t.Helper()

	core, native := prepareRawDeleteRoots(t, false)
	workspaces, revisions, temp := filepath.Join(core, "workspaces"), t.TempDir(), t.TempDir()
	inputs := t.TempDir()
	original := []string{
		filepath.Join(core, locator),
		filepath.Join(workspaces, "data", artifactCopyHash("RUN:"+firstRunID), "copy-result.tmp"),
		filepath.Join(revisions, firstRevision, "ledgerRevisionContent-"+strings.Repeat("a", 64)+".json"),
		filepath.Join(inputs, firstRevision, "reconciliationManifest-"+strings.Repeat("b", 64)+".json"),
	}
	for _, path := range original {
		writeSessionCopyFile(t, path, "target-fixture")
	}
	other := filepath.Join(native, "objects", publishingCopyID)
	writeSessionCopyFile(t, other, "fixture")

	return map[string]string{
		"TRADING_REVIEW_BOOK_DELETE_CORE_RAW_ROOT":       core,
		"TRADING_REVIEW_BOOK_DELETE_GO_RAW_ROOT":         native,
		"TRADING_REVIEW_BOOK_DELETE_STORAGE_ID":          sessionCopyStorageID,
		"TRADING_REVIEW_BOOK_DELETE_CORE_WORKSPACE_ROOT": workspaces,
		"TRADING_REVIEW_BOOK_DELETE_REVISION_ROOT":       revisions,
		"TRADING_REVIEW_BOOK_DELETE_ANALYSIS_INPUT_ROOT": inputs,
		"TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS":     temp,
	}, original, other
}

func bookWorkerRuntimeSettings(t *testing.T, f fixture, values map[string]string, server *httptest.Server) {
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
	values["TRADING_REVIEW_DATABASE_URL"] = dsn.String()
	values["TRADING_REVIEW_WORKER_MODE"] = "book-deletion"
	values["TRADING_REVIEW_WORKER_ADDR"] = "127.0.0.1:0"
	values["TRADING_REVIEW_STARTUP_TIMEOUT"] = "8s"
	values["TRADING_REVIEW_BOOK_DELETE_COMPUTE_ORIGIN"] = server.URL
	values["TRADING_REVIEW_BOOK_DELETE_COMPUTE_CA_FILE"] = cert
	values["TRADING_REVIEW_BOOK_DELETE_POLL_INTERVAL"] = "15ms"
	values["TRADING_REVIEW_BOOK_DELETE_COMPUTE_TIMEOUT"] = "2s"
	values["TRADING_REVIEW_BOOK_DELETE_TICK_TIMEOUT"] = "4s"
	values["TRADING_REVIEW_BOOK_DELETE_LEASE"] = "5s"
	values["REFINVEST_INTERNAL_API_KEY"] = "local-fixture-key"
}

func startDeletionWorkerMain(t *testing.T, parent context.Context, values map[string]string) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(parent)
	done := make(chan int, 1)
	var logs strings.Builder
	go func() {
		done <- bootstrap.Main(ctx, config.Worker, func(key string) (string, bool) {
			value, present := values[key]
			return value, present
		}, &logs)
		close(done)
	}()

	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("Worker exited with code %d\n%s", code, logs.String())
			}
		case <-time.After(5 * time.Second):
			t.Error("Worker did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func waitForBookReceipt(t *testing.T, f fixture, ready func(*bookdelete.Receipt) bool) *bookdelete.Receipt {
	t.Helper()
	timer := time.NewTicker(40 * time.Millisecond)
	defer timer.Stop()

	var receipt *bookdelete.Receipt
	for {
		select {
		case <-timer.C:
			var err error
			receipt, err = f.replay(freshBookDelete)
			if err != nil {
				t.Fatal(err)
			}
			if receipt != nil && ready(receipt) {
				return receipt
			}
			if receipt != nil && receipt.State == "FAILED" {
				t.Fatalf("request failed: %+v", receipt)
			}
		case <-f.context.Done():
			t.Fatalf("Worker did not reach expected progress: %+v", receipt)
		}
	}
}
