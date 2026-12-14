package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const accountRequestID int64 = requestID - 1

// SHA-256 of the Core fingerprint framing for the legacy Account ID 777.
const legacyAccountFingerprint = "e72ef07853593cac35f5b551cff869847ebd7024f10b1a22af8b951b8458eb3a"

var freshAccountDelete = accountdelete.Command{OwnerID: 9007199254740993, AccountID: accountID, Key: "delete-account"}

func (f fixture) installAccountAdmission(t *testing.T) {
	t.Helper()

	for _, path := range []string{
		"../../../../../../migrations/tradingrecord/0004_account_deletion_worksets.sql",
		"../../../../../../migrations/tradingrecord/0005_account_book_dependency_proofs.sql",
		"../../../../../../migrations/tradingrecord/0006_account_internal_book_primary.sql",
		"../../../../../../migrations/tradingrecord/0007_account_deletion_retained_book_scope.sql",
		"../../../../../../migrations/analysis/0001_account_deletion_inventory.sql",
	} {
		ddl, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, string(ddl))
	}
}

func (f fixture) accountAdmission(t *testing.T) accountdelete.Execute {
	t.Helper()

	execute, err := bootstrap.NewAccountDeletionAdmission(f.db.Pool, f.runner, func(
		ctx context.Context, scope *database.Scope, owner, revision int64,
	) error {
		// This fixture supplies only the in-Tx Member fence, independently of Book permissions.
		var allowed bool
		err := scope.Scan(ctx, f.db.Pool, `SELECT allowed AND revision=$2 FROM auth_member_access
WHERE member_id=$1 FOR SHARE`, []any{owner, revision}, &allowed)
		if err != nil {
			return accountdelete.ErrAuthorityUnavailable
		}
		if !allowed {
			return accountdelete.ErrAuthorityDenied
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return execute
}

func TestAccountAdmissionFreezesReceiptAndAllOwnedInventories(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, `UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1`, accountID)
	f.exec(t, `
INSERT INTO trading_books (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 401,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,'ACTIVE',created_at,updated_at
FROM trading_books WHERE id=$1::text::bigint`, bookID)
	f.exec(t, insertAnalysisIdentity, 11, ownerID, bookID)
	f.exec(t, insertReprocessingIdentity, 21, ownerID, bookID)
	f.exec(t, insertAnalysisIdentity, 12, "9007199254740994", "302")
	f.exec(t, insertReprocessingIdentity, 22, "9007199254740994", "302")

	admit := f.accountAdmission(t)
	receipt, err := admit(f.context, freshAccountDelete, 7, accountRequestID)
	want := accountdelete.AffectedResources{Accounts: 1, Books: 2, ImportSessions: 1, Artifacts: 1,
		LedgerRevisions: 1, AnalysisRuns: 1, ReprocessingRuns: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"}
	if err != nil || receipt.ID != accountRequestID || receipt.State != "REQUESTED" || receipt.Generation != 1 ||
		receipt.Affected != want || !receipt.RequestedAt.Equal(receipt.RevokedAt) || len(receipt.VerifiedComponents) != 0 {
		t.Fatalf("unexpected Account receipt: %+v, %v", receipt, err)
	}

	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING' AND deletion_generation=1 AND version=1)
   AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_type='TRADING_ACCOUNT')
   AND (SELECT count(*)=2 FROM trading_account_deletion_books WHERE request_id=$1
       AND live_at_admission AND independent_request_id IS NULL AND NOT requires_recovery)
   AND EXISTS (SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1 AND book_id=401)
   AND EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1 AND session_id=101 AND account_id=$2)
   AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND artifact_id=201 AND object_key='fixture-raw')
   AND (SELECT count(*)=1 FROM trading_deletion_revision_tasks WHERE request_id=$1)
   AND (SELECT count(*)=2 FROM trading_deletion_runtime_tasks WHERE request_id=$1 AND current_deletion_generation=1)
   AND (SELECT count(*)=1 FROM trading_deletion_dispatch_tasks WHERE request_id=$1)
   AND EXISTS (SELECT 1 FROM trading_analysis_account_deletion_tasks WHERE request_id=$1 AND run_id=11)
   AND EXISTS (SELECT 1 FROM trading_reprocessing_account_deletion_tasks WHERE request_id=$1 AND run_id=21)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)
   AND EXISTS (SELECT 1 FROM trading_books WHERE id=401 AND status='ACTIVE' AND deletion_generation=0)`)

	again, err := admit(f.context, freshAccountDelete, 7, 0)
	if err != nil || !reflect.DeepEqual(receipt, again) {
		t.Fatalf("original receipt not replayed: %+v, %v", again, err)
	}
	conflict := freshAccountDelete
	conflict.AccountID = 202
	if _, err := admit(f.context, conflict, 7, 0); !errors.Is(err, accountdelete.ErrConflict) {
		t.Fatalf("same key accepted a different Account: %v", err)
	}
	newKey := freshAccountDelete
	newKey.Key = "another-account-deletion"
	if _, err := admit(f.context, newKey, 7, accountRequestID-1); !errors.Is(err, accountdelete.ErrDeleted) {
		t.Fatalf("different key admitted already blocked Account: %v", err)
	}
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("new Book deletion admitted after Account block: %v", err)
	}
}

func TestAccountAdmissionLinksLiveIndependentBookWithoutCopyingItsWork(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	bookHolder, releaseBook, bookDone := pauseDeletionAtCommit(t, f)
	admit := f.accountAdmission(t)
	done := make(chan error, 1)
	var receipt accountdelete.Receipt
	go func() {
		var err error
		receipt, err = admit(f.context, freshAccountDelete, 7, accountRequestID)
		done <- err
	}()
	waitForBlocker(t, f, bookHolder, "")
	releaseBook()
	if r := readDeletionResult(t, f, bookDone); r.err != nil {
		t.Fatal(r.err)
	}
	if err := waitControlResult(t, f, done); err != nil || receipt.Affected.Books != 1 || receipt.Affected.ImportSessions != 1 {
		t.Fatalf("Account missed live Book membership: %+v, %v", receipt, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1
    AND live_at_admission AND independent_request_id=9223372036854775805 AND book_generation=1)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1 AND account_id=$2)`)

	worker := f.bookWorker(t)
	lease, err := worker.Claim(f.context, testLease)
	if err != nil || lease == nil || lease.RequestID != requestID {
		t.Fatalf("claim independent request: %v", err)
	}
	f.exec(t, `UPDATE trading_account_deletion_books SET book_generation=2 WHERE request_id=$1`, accountRequestID)
	if _, err := worker.BeginCancellation(f.context, *lease); !errors.Is(err, bookdelete.ErrExecutionControl) {
		t.Fatalf("unmatched dependency authorized Book work: %v", err)
	}
	f.exec(t, `UPDATE trading_account_deletion_books SET book_generation=1 WHERE request_id=$1`, accountRequestID)
	started, err := worker.BeginCancellation(f.context, *lease)
	if err != nil || started.Phase != bookdelete.PhaseCancellingJobs || started.RequestID != requestID {
		t.Fatalf("Book could not continue its original request: %v", err)
	}
}

func TestAccountAdmissionRetainsPurgedBookDependencyAndUnboundWitness(t *testing.T) {
	f, _, _ := claimObjectPurge(t)
	f.installAccountAdmission(t)
	f.exec(t, `
INSERT INTO trading_deletion_requests (
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,requested_at,revoked_at,updated_at,backup_purge_due_at)
VALUES (77,9007199254740993,'TRADING_BOOK',78,'BOOK_SUBTREE','PURGING_OBJECTS',1,
    0,1,0,0,0,0,0,now(),now(),now(),now()+interval '30 days');`)

	receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, accountRequestID)
	if err != nil || receipt.Affected != (accountdelete.AffectedResources{Accounts: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"}) {
		t.Fatalf("past Book count leaked into the live snapshot: %+v, %v", receipt, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1
    AND NOT live_at_admission AND independent_request_id=9223372036854775805)
AND EXISTS (SELECT 1 FROM trading_account_deletion_unresolved_books WHERE request_id=$1 AND unbound_request_id=77)
AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1 AND book_id=78)
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING')`)
}

func TestAccountAdmissionRollsBackIfAnalysisCannotPersist(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, `ALTER TABLE trading_analysis_account_deletion_worksets ADD CHECK (false)`)

	receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, accountRequestID)
	if receipt.ID != 0 || !errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed module returned an Account receipt: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='ACTIVE' AND deletion_generation=0 AND version=0)
AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1)
AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_account_deletion_worksets WHERE request_id=$1)`)
}

func TestAccountAdmissionCommitBlocksWaitingBook(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, `
CREATE FUNCTION pause_account_workset() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(TG_TABLE_SCHEMA),55);
    RETURN NEW;
END;
$$;
CREATE CONSTRAINT TRIGGER pause_account_workset AFTER INSERT ON trading_account_deletion_books
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION pause_account_workset();`)

	barrier, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = barrier.Rollback(ctx)
	})
	var barrierPID int32
	err = barrier.QueryRow(f.context, `
SELECT pg_backend_pid() FROM pg_advisory_xact_lock(hashtext(current_schema()),55)`).Scan(&barrierPID)
	if err != nil {
		t.Fatal(err)
	}

	admitAccount := f.accountAdmission(t)
	accountDone := make(chan error, 1)
	go func() {
		_, err := admitAccount(f.context, freshAccountDelete, 7, accountRequestID)
		accountDone <- err
	}()
	waitForBlocker(t, f, barrierPID, "advisory")
	var accountPID int32
	err = f.db.Pool.QueryRow(f.context, `
SELECT pid FROM pg_stat_activity WHERE $1::integer=ANY(pg_blocking_pids(pid)) AND wait_event='advisory'`, barrierPID).Scan(&accountPID)
	if err != nil {
		t.Fatal(err)
	}

	admitBook := f.runtimeAdmission(t)
	bookDone := make(chan error, 1)
	go func() {
		_, err := admitBook(f.context, freshBookDelete, 7, requestID)
		bookDone <- err
	}()
	waitForBlocker(t, f, accountPID, "")
	if err := barrier.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, accountDone); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, bookDone); !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("waiting Book admission bypassed committed Account deletion: %v", err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='REQUESTED')
AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE target_type='TRADING_BOOK')`)
}

func TestAccountAdmissionReplaysLegacyReceiptWithoutAccountRow(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.seedLegacyAccountReceipt(t)

	admit := f.accountAdmission(t)
	cmd := accountdelete.Command{OwnerID: freshAccountDelete.OwnerID, AccountID: 777, Key: "legacy-account"}
	r, err := admit(f.context, cmd, 7, 0)
	if err != nil || r.ID != 61 || r.State != "PURGING_OBJECTS" || r.Generation != 2 ||
		r.Affected.SnapshotStatus != "LEGACY_PARTIAL" || r.Affected.Books != 3 || r.Affected.ImportSessions != 9 ||
		!reflect.DeepEqual(r.VerifiedComponents, []string{"PRIMARY_DATA"}) {
		t.Fatalf("legacy receipt was reconstructed: %+v, %v", r, err)
	}
	if _, err := admit(f.context, cmd, 6, 0); !errors.Is(err, accountdelete.ErrAuthorityDenied) {
		t.Fatalf("stale Member revision bypassed fence: %v", err)
	}
}

func (f fixture) seedLegacyAccountReceipt(t *testing.T) {
	t.Helper()
	f.exec(t, `
INSERT INTO trading_deletion_requests (
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,requested_at,revoked_at,updated_at,backup_purge_due_at)
VALUES (61,9007199254740993,'TRADING_ACCOUNT',777,'ACCOUNT_SUBTREE','PURGING_OBJECTS',2,
    1,3,9,11,0,0,0,now(),now(),now(),now()+interval '30 days');
INSERT INTO trading_deletion_checkpoints
SELECT id,'PRIMARY_DATA',requested_at FROM trading_deletion_requests WHERE id=61;`)
	f.exec(t, `
INSERT INTO trading_idempotency VALUES (9007199254740993,'deleteTradingAccount','legacy-account',$1,61)`, legacyAccountFingerprint)
}

func (f fixture) expectAccountState(t *testing.T, query string) {
	t.Helper()

	var ok bool
	err := f.db.Other.QueryRow(f.context, query, accountRequestID, accountID).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("unexpected persisted Account deletion state: %t, %v", ok, err)
	}
}
