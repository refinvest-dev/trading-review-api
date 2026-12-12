package bookdeletion_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func (f fixture) accountWorker(t *testing.T) *deletion.AccountWorker {
	t.Helper()

	worker, err := bootstrap.NewAccountDeletionWorker(f.db.Pool, f.runner)
	if err != nil {
		t.Fatal(err)
	}
	return worker
}

func (f fixture) admitAccountForWorker(t *testing.T) {
	t.Helper()

	if _, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, accountRequestID); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) claimAccount(t *testing.T, worker *deletion.AccountWorker) accountdelete.Lease {
	t.Helper()

	lease, err := worker.Claim(f.context, testLease)
	if err != nil || lease == nil || lease.RequestID != accountRequestID || lease.AccountID != accountID ||
		lease.OwnerID != freshAccountDelete.OwnerID || lease.Generation != 1 || lease.Token[6]>>4 != 4 {
		t.Fatalf("invalid Account claim (present: %t): %v", lease != nil, err)
	}
	return *lease
}

func TestAccountWorkerClaimsRequestOnlyAndResumesWithNewToken(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	first := f.accountWorker(t)

	blocker, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback(f.context) }()
	if _, err := blocker.Exec(f.context, "SELECT id FROM trading_deletion_requests WHERE id=$1 FOR UPDATE", accountRequestID); err != nil {
		t.Fatal(err)
	}
	if claim, err := first.Claim(f.context, testLease); err != nil || claim != nil {
		t.Fatalf("locked request was not skipped: %v", err)
	}
	if err := blocker.Rollback(f.context); err != nil {
		t.Fatal(err)
	}

	lease := f.claimAccount(t, first)
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='REQUESTED' AND version=0 AND execution_lease_token IS NOT NULL)
AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)

	other := f
	other.db.Pool = f.db.Other
	restarted := bindFixture(t, f.context, other.db).accountWorker(t)
	if claim, err := restarted.Claim(f.context, testLease); err != nil || claim != nil {
		t.Fatalf("active lease was reclaimed: %v", err)
	}

	plan, err := first.Plan(f.context, lease, 0, 100)
	if err != nil || plan.Lease.Version != 1 || plan.Lease.Phase != accountdelete.PhaseCancellingJobs ||
		plan.Lease.Token != lease.Token || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookInternal {
		t.Fatalf("first execution plan: %v", err)
	}
	repeated, err := first.Plan(f.context, lease, 0, 100)
	if err != nil || repeated.Lease != plan.Lease {
		t.Fatalf("original start replay advanced twice: %v", err)
	}

	f.exec(t, "UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1", accountRequestID)
	latest := f.claimAccount(t, restarted)
	if latest.Version != plan.Lease.Version || latest.Phase != plan.Lease.Phase || latest.Token == lease.Token {
		t.Fatal("restart did not recover the phase and issue a new token")
	}
	if _, err := first.Plan(f.context, plan.Lease, 0, 1); !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("old token could still plan: %v", err)
	}
	if _, err := first.Defer(f.context, plan.Lease, time.Second); !errors.Is(err, accountdelete.ErrLeaseLost) {
		t.Fatalf("old token could change the schedule: %v", err)
	}
	if again, err := restarted.Plan(f.context, latest, 0, 1); err != nil || again.Lease != latest {
		t.Fatalf("restart could not plan the captured work: %v", err)
	}
}

func TestAccountWorkerRecoversTheFirstPlanAfterCommitReplyIsLost(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)

	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	interrupted := f.db
	interrupted.Pool = wire.Pool

	unknown, err := bindFixture(t, f.context, interrupted).accountWorker(t).Plan(f.context, lease, 0, 1)
	if !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) || unknown.Lease.RequestID != 0 || len(unknown.Books) != 0 {
		t.Fatalf("lost commit reply exposed a plan: %v", err)
	}
	if fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatal("expected a committed but unacknowledged phase change")
	}

	recovered, err := worker.Plan(f.context, lease, 0, 1)
	if err != nil || recovered.Lease.Version != lease.Version+1 ||
		recovered.Lease.Phase != accountdelete.PhaseCancellingJobs || recovered.Lease.Token != lease.Token ||
		len(recovered.Books) != 1 || recovered.Books[0].Disposition != accountdelete.BookInternal {
		t.Fatalf("committed plan was not recovered under the original lease: %v", err)
	}
}

func TestAccountWorkerPlansBoundedBookPagesAndKeepsUnboundWorkVisible(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, `
INSERT INTO trading_books (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 401,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,'ACTIVE',created_at,updated_at
FROM trading_books WHERE id=$1::text::bigint`, bookID)
	f.exec(t, `
INSERT INTO trading_deletion_requests (
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,requested_at,revoked_at,updated_at,backup_purge_due_at)
VALUES (77,9007199254740993,'TRADING_BOOK',78,'BOOK_SUBTREE','PURGING_OBJECTS',1,
    0,1,0,0,0,0,0,now(),now(),now(),now()+interval '30 days');`)
	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal(err)
	}
	f.admitAccountForWorker(t)

	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)
	first, err := worker.Plan(f.context, lease, 0, 1)
	if err != nil || !first.HasMore || !first.HasUnboundBooks || len(first.Books) != 1 ||
		first.Books[0] != (accountdelete.BookWork{BookID: 401, Disposition: accountdelete.BookInternal}) {
		t.Fatalf("first Book page: %+v, %v", first.Books, err)
	}
	second, err := worker.Plan(f.context, first.Lease, first.Books[0].BookID, 1)
	if err != nil || second.HasMore || !second.HasUnboundBooks || len(second.Books) != 1 ||
		second.Books[0].Disposition != accountdelete.BookWaiting || second.Books[0].IndependentRequestID == nil ||
		*second.Books[0].IndependentRequestID != requestID {
		t.Fatalf("independent Book page: %+v, %v", second.Books, err)
	}

	f.exec(t, "UPDATE trading_book_deletion_parents SET account_id=202 WHERE request_id=$1", requestID)
	mismatched, err := worker.Plan(f.context, first.Lease, first.Books[0].BookID, 1)
	if err != nil || len(mismatched.Books) != 1 || mismatched.Books[0].Disposition != accountdelete.BookRecoveryRequired {
		t.Fatalf("mismatched parent resolved dependency: %+v, %v", mismatched.Books, err)
	}
}

func TestAccountWorkerRequiresProofForCompletedIndependentBook(t *testing.T) {
	f, _, _ := claimObjectPurge(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	f.exec(t, "UPDATE trading_deletion_requests SET state='COMPLETED',completed_at=clock_timestamp() WHERE id=$1", requestID)

	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)
	plan, err := worker.Plan(f.context, lease, 0, 1)
	if err != nil || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookProofRequired {
		t.Fatalf("Book completion did not remain a proof obligation: %+v, %v", plan.Books, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='CANCELLING_JOBS')
AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)
	f.exec(t, "UPDATE trading_deletion_requests SET state='FAILED',completed_at=NULL WHERE id=$1", requestID)
	failed, err := worker.Plan(f.context, plan.Lease, 0, 1)
	if err != nil || len(failed.Books) != 1 || failed.Books[0].Disposition != accountdelete.BookRecoveryRequired {
		t.Fatalf("failed Book work did not require recovery: %+v, %v", failed.Books, err)
	}
}

func TestAccountWorkerLocksControlBeforePlanning(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	writer, holder := holdAccountControl(t, f)
	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)

	done := make(chan error, 1)
	go func() {
		_, err := worker.Plan(f.context, lease, 0, 1)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")
	if _, err := writer.Exec(f.context, "UPDATE trading_accounts SET deletion_generation=2 WHERE id=$1", accountID); err != nil {
		t.Fatal(err)
	}
	if err := writer.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, done); !errors.Is(err, accountdelete.ErrExecutionControl) {
		t.Fatalf("plan used stale Account authority: %v", err)
	}
}

func TestAccountWorkerRejectsIncompleteCoverageBeforePhaseChange(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	f.exec(t, "DELETE FROM trading_account_deletion_books WHERE request_id=$1", accountRequestID)

	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)
	plan, err := worker.Plan(f.context, lease, 0, 1)
	if !errors.Is(err, accountdelete.ErrIntegrity) || plan.Lease.RequestID != 0 || len(plan.Books) != 0 {
		t.Fatalf("missing Book was treated as empty work: %v", err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND state='REQUESTED' AND version=0 AND execution_lease_token IS NOT NULL)`)
}

func TestAccountWorkerDefersWithoutConsumingAttemptsAndClosesAtOriginalDeadline(t *testing.T) {
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	lease := f.claimAccount(t, worker)
	plan, err := worker.Plan(f.context, lease, 0, 1)
	if err != nil {
		t.Fatal(err)
	}

	waiting, err := worker.Defer(f.context, plan.Lease, 48*time.Hour)
	if err != nil || waiting.Failed || waiting.NextAttemptAt == nil {
		t.Fatalf("normal wait failed: %v", err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND attempt_count=0 AND next_attempt_at=requested_at+interval '24 hours'
    AND execution_lease_token IS NULL AND failure_code IS NULL)`)
	if claim, err := worker.Claim(f.context, testLease); err != nil || claim != nil {
		t.Fatalf("request was reclaimed ahead of its due time: %v", err)
	}

	f.exec(t, `
WITH expired AS (
    UPDATE trading_deletion_requests SET requested_at=requested_at-interval '25 hours',revoked_at=revoked_at-interval '25 hours'
    WHERE id=$1 RETURNING id,requested_at
)
UPDATE trading_deletion_worksets w SET captured_at=expired.requested_at FROM expired WHERE w.request_id=expired.id`, accountRequestID)
	overdue := f.claimAccount(t, worker)
	if _, err := worker.Plan(f.context, overdue, 0, 1); !errors.Is(err, accountdelete.ErrExecutionDeadline) {
		t.Fatalf("overdue request could still plan: %v", err)
	}
	failed, err := worker.Defer(f.context, overdue, time.Second)
	if err != nil || !failed.Failed || failed.NextAttemptAt != nil {
		t.Fatalf("deadline did not close the original Account request: %v", err)
	}
	f.expectAccountState(t, `
SELECT EXISTS(SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='FAILED'
    AND attempt_count=0 AND failure_code='DELETION_PARTIALLY_COMPLETED' AND execution_lease_token IS NULL)
AND EXISTS(SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1)
AND EXISTS(SELECT 1 FROM trading_account_deletion_books WHERE request_id=$1)
AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`)
}
