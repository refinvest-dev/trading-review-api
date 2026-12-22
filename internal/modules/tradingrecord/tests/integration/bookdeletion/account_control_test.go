package bookdeletion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountControlLetsAccountBlockWinBeforeBookAdmission(t *testing.T) {
	f := setupWrite(t)
	parent, holder := holdAccountControl(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")

	// Stand-in for the Account command's future writes while holding its control.
	if _, err := parent.Exec(f.context, `
UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1,version=version+1 WHERE id=$1`, accountID); err != nil {
		t.Fatal(err)
	}
	if err := parent.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := waitControlResult(t, f, done); !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("Book admission after Account block: %v", err)
	}
	f.assertNoAdmission(t)
}

func TestAccountControlLetsAccountSeeACommittedIndependentBookRequest(t *testing.T) {
	f := setupRunMembershipGuard(t)
	holder, release, bookDone := pauseDeletionAtCommit(t, f)
	accountDone := make(chan error, 1)
	var hasDependency bool
	go func() {
		accountDone <- f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
			const owner ident.OwnerID = 9007199254740993
			if _, err := bookscope.New(f.db.Pool, scope).LockAccount(ctx, owner, ident.AccountID(accountID)); err != nil {
				return err
			}
			return scope.Scan(ctx, f.db.Pool, `SELECT EXISTS (
SELECT 1 FROM trading_book_deletion_parents p
JOIN trading_deletion_requests r ON r.id=p.request_id
WHERE p.account_id=$1 AND p.owner_member_id=$2 AND r.id=$3 AND r.state='REQUESTED'
)`, []any{accountID, int64(owner), requestID}, &hasDependency)
		})
	}()
	waitForBlocker(t, f, holder, "")

	release()
	if result := readDeletionResult(t, f, bookDone); result.err != nil || result.receipt.ID != requestID {
		t.Fatalf("Book admission failed: %v", result.err)
	}
	if err := waitControlResult(t, f, accountDone); err != nil || !hasDependency {
		t.Fatalf("Account Tx missed the committed Book dependency: %t, %v", hasDependency, err)
	}
}

func TestRetainedBookWorkerLocksAccountControlAfterBothRootsAreGone(t *testing.T) {
	f, worker, lease := claimObjectPurge(t)
	f.exec(t, "DELETE FROM trading_accounts WHERE id=$1", accountID)
	parent, holder := holdAccountControl(t, f)

	done := make(chan error, 1)
	var started *bookdelete.Lease
	go func() {
		var err error
		started, err = worker.BeginObjectPurge(f.context, lease)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")
	if err := parent.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	err := waitControlResult(t, f, done)
	assertObjectPurgeLease(t, started, err, lease)
}

func TestBookAdmissionAndWorkerRejectMissingAccountControl(t *testing.T) {
	f := setupBookWorker(t)
	worker := f.bookWorker(t)
	claimed, err := worker.Claim(f.context, testLease)
	if err != nil || claimed == nil {
		t.Fatalf("claim before removing control: %v", err)
	}
	f.exec(t, "DELETE FROM trading_account_controls WHERE account_id=$1", accountID)

	if _, err := f.target(ownerID, bookID); !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("missing control allowed reading live Book target: %v", err)
	}
	if _, err := worker.BeginCancellation(f.context, *claimed); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("lease advanced without the Account control: %v", err)
	}
	assertCancellationPhase(t, f, bookdelete.PhaseRequested)
}

func holdAccountControl(t *testing.T, f fixture) (pgx.Tx, int32) {
	t.Helper()

	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = tx.Rollback(ctx)
	})

	var holder int32
	err = tx.QueryRow(f.context, `SELECT pg_backend_pid() FROM trading_account_controls
WHERE account_id=$1 AND owner_member_id=$2::text::bigint FOR UPDATE`, accountID, ownerID).Scan(&holder)
	if err != nil {
		t.Fatal(err)
	}
	return tx, holder
}

func waitControlResult(t *testing.T, f fixture, done <-chan error) error {
	t.Helper()

	select {
	case err := <-done:
		return err
	case <-f.context.Done():
		t.Fatal("transaction did not finish")
		return f.context.Err()
	}
}
