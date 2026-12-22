package bookdeletion_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const internalBookID int64 = 9223372036854775807

func TestAccountInternalNormalizationStoresOnlyItsBookEvidence(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, `
INSERT INTO trading_books (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 401,account_id,owner_member_id,venue,'another Book',product_family,position_mode,settlement_asset,review_timezone,'ACTIVE',created_at,updated_at
FROM trading_books WHERE id=$1`, internalBookID)
	f.exec(t, `
INSERT INTO trading_import_sessions VALUES (401,401,9007199254740993,3);
INSERT INTO trading_normalization_runs
VALUES ('00000000-0000-0000-0000-000000000303',401,401,9007199254740993,'00000000-0000-0000-0000-000000000404',NULL,3)`)
	worker, lease := startAccountNormalization(t, f)

	var calls atomic.Int32
	purge := prepareAccountNormalizationClient(t, func(w http.ResponseWriter, req *http.Request) {
		var payload map[string]any
		wantID := strconv.FormatInt(accountRequestID, 10)
		err := json.NewDecoder(req.Body).Decode(&payload)
		if err != nil || req.Method != http.MethodPut || req.URL.Path != "/trading-review/normalization-runs/"+firstRunID+"/deletion" ||
			payload["coreImportSessionId"] != "101" || payload["sourceDeletionGeneration"] != float64(2) ||
			payload["deletionRequestId"] != wantID || payload["deletionGeneration"] != float64(1) {
			t.Error("wrong Account cleanup identity sent to Compute")
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		// The remote effect may run while another connection locks the same control.
		if _, err := f.db.Other.Exec(req.Context(), `
SELECT account_id FROM trading_account_controls WHERE account_id=$1 FOR UPDATE NOWAIT`, accountID); err != nil {
			t.Error("Compute call kept the Account control locked")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		reply := map[string]any{
			"coreNormalizationRunId": firstRunID, "coreImportSessionId": "101", "sourceDeletionGeneration": 2,
			"deletionRequestId": wantID, "deletionGeneration": 1,
			"state": "PENDING", "verifiedAbsentAt": nil, "retryAfterSeconds": 60,
		}
		switch calls.Add(1) {
		case 1:
			reply["deletionRequestId"] = strconv.FormatInt(requestID, 10)
		case 3:
			reply["state"], reply["verifiedAbsentAt"], reply["retryAfterSeconds"] = "ABSENT", "2026-12-07T15:04:05Z", nil
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	})

	book := accountdelete.InternalBook{ID: internalBookID}
	if _, err := worker.ProcessInternalNormalization(f.context, lease, book, purge); !errors.Is(err, bookdelete.ErrNormalizationReceipt) {
		t.Fatalf("wrong request receipt accepted: %v", err)
	}
	pending, err := worker.ProcessInternalNormalization(f.context, lease, book, purge)
	if err != nil || pending.RetryAfter != time.Minute {
		t.Fatalf("pending receipt: %+v, %v", pending, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='CANCELLING_JOBS' AND execution_lease_token IS NULL AND next_attempt_at>statement_timestamp()
    AND attempt_count=0)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)
	if early, err := worker.Claim(f.context, testLease); err != nil || early != nil {
		t.Fatalf("pending receipt ignored retry delay: %v", err)
	}

	f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, accountRequestID)
	lease = f.claimAccount(t, worker)
	absent, err := worker.ProcessInternalNormalization(f.context, lease, book, purge)
	if err != nil || absent.VerifiedAbsentAt.IsZero() {
		t.Fatalf("absence receipt: %+v, %v", absent, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='CANCELLING_JOBS'
    AND execution_lease_token IS NULL AND attempt_count=0)
AND (SELECT count(*)=2 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL
    AND run_id='00000000-0000-0000-0000-000000000301' AND deletion_generation=2 AND current_deletion_generation=1)
AND (SELECT count(*)=1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NULL
    AND run_id='00000000-0000-0000-0000-000000000303')
AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE target_type='TRADING_BOOK')
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)

	lease = f.claimAccount(t, worker)
	empty, err := worker.ProcessInternalNormalization(f.context, lease, book, purge)
	if err != nil || empty.Valid() || calls.Load() != 3 {
		t.Fatalf("verified Run was called again: %+v, %v", empty, err)
	}
}

func TestAccountInternalNormalizationRejectsInvalidControlAndEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		book accountdelete.InternalBook
		want error
	}{
		{"other Book", "", accountdelete.InternalBook{ID: 302}, accountdelete.ErrExecutionControl},
		{"other Book generation", "", accountdelete.InternalBook{ID: internalBookID, Generation: 1}, accountdelete.ErrExecutionControl},
		{name: "missing attempt", sql: "DELETE FROM trading_deletion_runtime_tasks", want: accountdelete.ErrIntegrity},
		{name: "missing dispatch", sql: "DELETE FROM trading_deletion_dispatch_tasks", want: accountdelete.ErrIntegrity},
		{name: "wrong Session", sql: "UPDATE trading_deletion_runtime_tasks SET session_id=102", want: accountdelete.ErrIntegrity},
		{name: "wrong Account generation", sql: "UPDATE trading_deletion_runtime_tasks SET current_deletion_generation=4", want: accountdelete.ErrIntegrity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupRunMembershipGuard(t)
			f.installAccountAdmission(t)
			worker, lease := startAccountNormalization(t, f)
			if tc.sql != "" {
				f.exec(t, tc.sql)
			}
			book := tc.book
			if book.ID == 0 {
				book.ID = internalBookID
			}
			_, err := worker.ProcessInternalNormalization(f.context, lease, book, unexpectedAccountPurge(t))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestAccountInternalNormalizationCannotBorrowIndependentRequest(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal(err)
	}
	worker, lease := startAccountNormalization(t, f)

	book := accountdelete.InternalBook{ID: internalBookID, Generation: 1}
	_, err := worker.ProcessInternalNormalization(f.context, lease, book, unexpectedAccountPurge(t))
	if !errors.Is(err, accountdelete.ErrExecutionControl) {
		t.Fatalf("independent Book was accepted under Account lease: %v", err)
	}
}

func TestAccountInternalNormalizationRejectsAReceiptAfterLeaseExpiry(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	worker, lease := startAccountNormalization(t, f)

	result, err := worker.ProcessInternalNormalization(f.context, lease, accountdelete.InternalBook{ID: internalBookID},
		func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second'
WHERE id=$1`, accountRequestID)
			return bookdelete.NormalizationResult{VerifiedAbsentAt: time.Now()}, nil
		})
	if !errors.Is(err, accountdelete.ErrLeaseLost) || result.Valid() {
		t.Fatalf("stale receipt was accepted: %+v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND version=1)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)
}

func TestAccountInternalNormalizationRecoversAfterFinishCommitReplyIsLost(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	worker, lease := startAccountNormalization(t, f)
	book := accountdelete.InternalBook{ID: internalBookID}

	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	var savingProof bool
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "UPDATE trading_deletion_runtime_tasks SET verified_at=") {
			savingProof = true
		}
		if data.SQL == "commit" && savingProof && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	interrupted := f.db
	interrupted.Pool = wire.Pool
	result, err := bindFixture(t, f.context, interrupted).accountWorker(t).ProcessInternalNormalization(f.context, lease, book,
		func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
			return bookdelete.NormalizationResult{VerifiedAbsentAt: time.Now()}, nil
		})
	if !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) || result.Valid() {
		t.Fatalf("lost commit reply exposed proof: %+v, %v", result, err)
	}
	if fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatal("expected a committed but unacknowledged Run proof")
	}

	lease = f.claimAccount(t, worker)
	result, err = worker.ProcessInternalNormalization(f.context, lease, book, unexpectedAccountPurge(t))
	if err != nil || result.Valid() {
		t.Fatalf("restarted worker failed to recover recorded proof: %+v, %v", result, err)
	}
}

func startAccountNormalization(t *testing.T, f fixture) (*deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	plan, err := worker.Plan(f.context, f.claimAccount(t, worker), 0, 100)
	if err != nil {
		t.Fatal("start Account cleanup:", err)
	}
	return worker, plan.Lease
}

func prepareAccountNormalizationClient(t *testing.T, handler http.HandlerFunc) bookdelete.PurgeNormalization {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	purge, closeClient, err := recorddeletion.PrepareNormalizationPurge(recorddeletion.NormalizationOptions{
		Origin: server.URL, RootCAs: roots, Timeout: 3 * time.Second,
		Credential: func(context.Context) (string, error) { return "local-fixture-key", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	return purge
}

func unexpectedAccountPurge(t *testing.T) bookdelete.PurgeNormalization {
	t.Helper()
	return func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
		t.Error("called Compute for invalid cleanup work")
		return bookdelete.NormalizationResult{}, errors.New("unexpected Compute call")
	}
}
