package bookdeletion_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

func TestAccountDeletionWorkerMainCompletesAndResumes(t *testing.T) {
	for _, mode := range []string{"live lease", "saved checkpoint"} {
		t.Run(mode, func(t *testing.T) {
			f := accountCopyFixture(t)
			f.exec(t, primaryDataFixture)
			locator := "objects/" + rawCopyObjectID
			f.exec(t, "UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201", locator)
			// Put the only Book with a Run after the first 100 Book IDs.
			f.exec(t, `
INSERT INTO trading_books (id,owner_member_id,account_id,venue,display_name,product_family,position_mode,
    settlement_asset,review_timezone,status,created_at,updated_at)
SELECT i,$1,$2,'BINANCE','Fixture '||i,'LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',
    statement_timestamp(),statement_timestamp()
FROM generate_series(2000,2100) i`, ownerID, accountID)
			f.admitAccountForWorker(t)

			settings, originals, other := bookWorkerStorage(t, locator)
			var spool string
			if mode == "saved checkpoint" {
				spool = filepath.Join(settings["TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS"], coreSpool, "payload-123.spool")
				writeSessionCopyFile(t, spool, "fixture")
			}
			var calls atomic.Int32
			firstCall := make(chan struct{})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				requestID := strconv.FormatInt(accountRequestID, 10)
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPut ||
					r.URL.Path != "/trading-review/normalization-runs/"+firstRunID+"/deletion" ||
					r.Header.Get("X-Internal-Api-Key") != "local-fixture-key" ||
					payload["deletionRequestId"] != requestID || payload["deletionGeneration"] != float64(1) {
					t.Error("wrong Account Compute deletion request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if calls.Add(1) == 1 && mode == "live lease" {
					close(firstCall)
					<-r.Context().Done()
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"coreNormalizationRunId": firstRunID, "coreImportSessionId": "101", "sourceDeletionGeneration": 2,
					"deletionRequestId": requestID, "deletionGeneration": 1, "state": "ABSENT",
					"verifiedAbsentAt": time.Now().UTC().Format(time.RFC3339Nano), "retryAfterSeconds": nil,
				})
			}))
			t.Cleanup(server.Close)
			settings = accountWorkerRuntimeSettings(t, f, settings, server)

			stop := startDeletionWorkerMain(t, f.context, settings)
			wantCalls := int32(1)
			if mode == "live lease" {
				select {
				case <-firstCall:
				case <-f.context.Done():
					t.Fatal("Account Worker did not find the captured Run")
				}
				stop()
				wantCalls++
				f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='CANCELLING_JOBS' AND execution_lease_token IS NOT NULL AND attempt_count=0)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)
			} else {
				waitForAccountReceipt(t, f, func(receipt accountdelete.Receipt) bool {
					return slices.Contains(receipt.VerifiedComponents, "COMPUTE_RUNTIME")
				})
				stop()
				if err := os.Remove(spool); err != nil {
					t.Fatal(err)
				}
			}

			stop = startDeletionWorkerMain(t, f.context, settings)
			receipt := waitForAccountReceipt(t, f, func(receipt accountdelete.Receipt) bool {
				return receipt.State == "COMPLETED"
			})
			stop()
			if receipt.ID != accountRequestID || receipt.CompletedAt == nil || receipt.Affected.Books != 102 ||
				calls.Load() != wantCalls || len(receipt.VerifiedComponents) != 6 {
				t.Fatalf("unexpected completion receipt or Compute calls: %+v, %d", receipt, calls.Load())
			}
			for _, path := range originals {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("target fixture file was not removed: %v", err)
				}
			}
			requireCopyFile(t, other)
			f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2)
AND EXISTS (SELECT 1 FROM trading_books WHERE id=302 AND account_id=202)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND execution_lease_token IS NOT NULL)`)
		})
	}
}

func TestAccountDeletionWorkerMainWaitsForIndependentBook(t *testing.T) {
	f, bookWorker, bookLease := prepareBookCompletion(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	settings, _, _ := bookWorkerStorage(t, "objects/"+rawCopyObjectID)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("independent Book was processed under the Account lease")
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	settings = accountWorkerRuntimeSettings(t, f, settings, server)

	stop := startDeletionWorkerMain(t, f.context, settings)
	waitForAccountReceipt(t, f, func(receipt accountdelete.Receipt) bool {
		if receipt.State != accountdelete.PhaseCancellingJobs {
			return false
		}
		var waiting bool
		err := f.db.Other.QueryRow(f.context, `
SELECT execution_lease_token IS NULL AND attempt_count=0 AND next_attempt_at>statement_timestamp()
FROM trading_deletion_requests WHERE id=$1`, accountRequestID).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		return waiting
	})
	stop()
	if done, err := bookWorker.Complete(f.context, bookLease); err != nil || !done {
		t.Fatalf("independent Book did not complete: %v, %v", done, err)
	}
	f.exec(t, "UPDATE trading_deletion_requests SET next_attempt_at=clock_timestamp() WHERE id=$1", accountRequestID)
	stop = startDeletionWorkerMain(t, f.context, settings)
	waitForAccountReceipt(t, f, func(receipt accountdelete.Receipt) bool { return receipt.State == "COMPLETED" })
	stop()
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_account_deletion_book_proofs WHERE request_id=$1 AND book_request_id<>$1)
AND EXISTS (SELECT 1 FROM trading_account_controls WHERE account_id=$2)`)
}

func TestAccountDeletionWorkerMainClosesExpiredRetainedRequest(t *testing.T) {
	f, worker, lease := prepareAccountCompletion(t, "internal")
	lease = purgeAccountForCompletion(t, f, worker, lease)
	enterAccountObjectPurge(t, f, worker, lease)
	f.exec(t, `
WITH expired AS (
    UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '25 hours',
        execution_lease_expires_at=clock_timestamp() WHERE id=$1
    RETURNING id,requested_at
)
UPDATE trading_deletion_worksets w SET captured_at=expired.requested_at FROM expired WHERE w.request_id=expired.id`, accountRequestID)
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='DERIVED_RESULTS'`, accountRequestID)
	settings, _, _ := bookWorkerStorage(t, "objects/"+rawCopyObjectID)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("expired request attempted Compute work")
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	settings = accountWorkerRuntimeSettings(t, f, settings, server)

	stop := startDeletionWorkerMain(t, f.context, settings)
	receipt := waitForAccountReceipt(t, f, func(receipt accountdelete.Receipt) bool { return receipt.State == "FAILED" })
	stop()
	if receipt.CompletedAt != nil || receipt.FailureCode == nil || *receipt.FailureCode != "DELETION_PARTIALLY_COMPLETED" ||
		!slices.Contains(receipt.VerifiedComponents, "PRIMARY_DATA") {
		t.Fatalf("expired request lost retained evidence: %+v", receipt)
	}
}

func accountWorkerRuntimeSettings(t *testing.T, f fixture, values map[string]string, server *httptest.Server) map[string]string {
	t.Helper()
	bookWorkerRuntimeSettings(t, f, values, server)
	settings := make(map[string]string, len(values))
	for name, value := range values {
		settings[strings.Replace(name, "TRADING_REVIEW_BOOK_DELETE_", "TRADING_REVIEW_ACCOUNT_DELETE_", 1)] = value
	}
	settings["TRADING_REVIEW_WORKER_MODE"] = "account-deletion"
	return settings
}

func waitForAccountReceipt(t *testing.T, f fixture, reached func(accountdelete.Receipt) bool) accountdelete.Receipt {
	t.Helper()
	read := f.accountAdmission(t)
	timer := time.NewTicker(40 * time.Millisecond)
	defer timer.Stop()

	var receipt accountdelete.Receipt
	for {
		select {
		case <-timer.C:
			var err error
			receipt, err = read(f.context, freshAccountDelete, 7, 0)
			if err != nil {
				t.Fatal(err)
			}
			if reached(receipt) {
				return receipt
			}
			if receipt.State == "FAILED" {
				t.Fatalf("Account request failed: %+v", receipt)
			}
		case <-f.context.Done():
			t.Fatalf("Account Worker did not reach expected progress: %+v", receipt)
		}
	}
}
