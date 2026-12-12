package bookdeletion_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const insertAnalysisIdentity = `INSERT INTO trading_analysis_run_identities
(id,owner_member_id,trading_book_id) VALUES ($1,$2::text::bigint,$3::text::bigint)`

const insertReprocessingIdentity = `INSERT INTO trading_reprocessing_run_identities
(id,owner_member_id,trading_book_id) VALUES ($1,$2::text::bigint,$3::text::bigint)`

type deletionResult struct {
	receipt bookdelete.Receipt
	err     error
}

func setupRunMembershipGuard(t *testing.T) fixture {
	t.Helper()

	f := setupRunInventory(t)
	f.installRunInventory(t, "analysis.sql")
	f.installRunInventory(t, "reprocessing.sql")
	return f
}

func TestBookRunIdentityCommitPrecedesDeletion(t *testing.T) {
	f := setupRunMembershipGuard(t)
	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = tx.Rollback(ctx)
	}()

	var pid int32
	if err := tx.QueryRow(f.context, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.context, insertAnalysisIdentity, 11, ownerID, bookID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.context, insertReprocessingIdentity, 21, ownerID, bookID); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(f.context)
	defer cancel()
	done := make(chan deletionResult, 1)
	admit := f.runtimeAdmission(t)
	go func() {
		receipt, err := admit(ctx, freshBookDelete, 7, requestID)
		done <- deletionResult{receipt, err}
	}()

	waitForBlocker(t, f, pid, "")
	if err := tx.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	result := readDeletionResult(t, f, done)
	if result.err != nil || result.receipt.Affected.AnalysisRuns != 1 || result.receipt.Affected.ReprocessingRuns != 1 {
		t.Fatalf("deletion did not include the committed Run identities: %+v", result)
	}

	var captured bool
	err = f.db.Other.QueryRow(f.context, `
SELECT EXISTS(SELECT 1 FROM trading_analysis_book_deletion_tasks WHERE request_id=$1 AND run_id=11)
   AND EXISTS(SELECT 1 FROM trading_reprocessing_book_deletion_tasks WHERE request_id=$1 AND run_id=21)`,
		requestID).Scan(&captured)
	if err != nil || !captured {
		t.Fatalf("deletion lost the captured Run IDs: %t, %v", captured, err)
	}
}

func TestBookRunIdentityWaitsForDeletionCommit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		insert string
	}{
		{name: "Analysis", insert: insertAnalysisIdentity},
		{name: "Reprocessing", insert: insertReprocessingIdentity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupRunMembershipGuard(t)
			pid, release, deleted := pauseDeletionAtCommit(t, f)

			done := make(chan error, 1)
			go func() {
				_, err := f.db.Other.Exec(f.context, tc.insert, 11, ownerID, bookID)
				done <- err
			}()

			waitForBlocker(t, f, pid, "")
			release()
			result := readDeletionResult(t, f, deleted)
			if result.err != nil || result.receipt.ID != requestID || result.receipt.Generation != 1 ||
				result.receipt.Affected.AnalysisRuns != 0 || result.receipt.Affected.ReprocessingRuns != 0 {
				t.Fatalf("unexpected deletion outcome: %+v", result)
			}
			requireFenceError(t, receive(t, done), "23514", "trading_run_identity_scope_available")

			var absent bool
			err := f.db.Other.QueryRow(f.context, `
SELECT NOT EXISTS(SELECT 1 FROM trading_analysis_run_identities)
   AND NOT EXISTS(SELECT 1 FROM trading_reprocessing_run_identities)
   AND NOT EXISTS(SELECT 1 FROM trading_analysis_book_deletion_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_reprocessing_book_deletion_tasks)`).Scan(&absent)
			if err != nil || !absent {
				t.Fatalf("late Run identity changed the deletion workset: %t, %v", absent, err)
			}
		})
	}
}

func TestBookRunIdentityRejectsScopeMismatchAndTombstone(t *testing.T) {
	f := setupRunMembershipGuard(t)
	_, err := f.db.Pool.Exec(f.context, insertAnalysisIdentity, 11, ownerID, "302")
	requireFenceError(t, err, "23503", "")

	f.exec(t, insertAnalysisIdentity, 11, ownerID, bookID)
	_, err = f.db.Pool.Exec(f.context, `UPDATE trading_analysis_run_identities SET id=12 WHERE id=11`)
	requireFenceError(t, err, "23514", "trading_run_identity_immutable")

	f.seedLegacyReceipt(t)
	f.exec(t, `INSERT INTO trading_deleted_resources VALUES ($1::text::bigint,'TRADING_BOOK',$2::text::bigint,$3)`,
		ownerID, bookID, requestID)
	_, err = f.db.Pool.Exec(f.context, insertReprocessingIdentity, 21, ownerID, bookID)
	requireFenceError(t, err, "23514", "trading_run_identity_scope_available")
}

func TestBookRunIdentityRequiresReadCommitted(t *testing.T) {
	f := setupRunMembershipGuard(t)
	tx, err := f.db.Other.BeginTx(f.context, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = tx.Rollback(ctx)
	}()

	_, err = tx.Exec(f.context, insertReprocessingIdentity, 21, ownerID, bookID)
	requireFenceError(t, err, "25000", "")
}

func TestBookRunIdentityWaitsForAccountControl(t *testing.T) {
	f := setupRunMembershipGuard(t)
	parent, holder := holdAccountControl(t, f)

	done := make(chan error, 1)
	go func() {
		_, err := f.db.Pool.Exec(f.context, insertAnalysisIdentity, 11, ownerID, bookID)
		done <- err
	}()
	waitForBlocker(t, f, holder, "")

	if _, err := parent.Exec(f.context, `
UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1,version=version+1 WHERE id=$1`, accountID); err != nil {
		t.Fatal(err)
	}
	if err := parent.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	requireFenceError(t, waitControlResult(t, f, done), "23514", "trading_run_identity_scope_available")
}

func requireFenceError(t *testing.T, err error, sqlState, constraint string) {
	t.Helper()

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != sqlState || pgErr.ConstraintName != constraint {
		t.Fatalf("unexpected Run identity write outcome: %v", err)
	}
}

// Pause a real Book deletion immediately before pgx sends its COMMIT. The
// observer and competing writer use connections outside the gated pool.
func pauseDeletionAtCommit(t *testing.T, f fixture) (int32, func(), <-chan deletionResult) {
	t.Helper()

	ctx, cancel := context.WithCancel(f.context)
	commitReady := make(chan struct{}, 1)
	released := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(released) }) }
	config := f.db.Pool.Config()
	config.MaxConns = 1
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" {
			commitReady <- struct{}{}
			select {
			case <-released:
			case <-ctx.Done():
			}
		}
	})
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		release()
		cancel()
		pool.Close()
	})

	var pid int32
	if err := pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("Book deletion transaction cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	admit, err := bootstrap.NewBookDeletionAdmission(pool, runner)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan deletionResult, 1)
	go func() {
		receipt, err := admit(ctx, freshBookDelete, 7, requestID)
		done <- deletionResult{receipt, err}
	}()
	select {
	case <-commitReady:
		return pid, release, done
	case result := <-done:
		t.Fatalf("deletion ended before COMMIT: %+v", result)
	case <-ctx.Done():
		t.Fatal("deletion did not reach COMMIT")
	}
	return 0, release, done
}

func readDeletionResult(t *testing.T, f fixture, done <-chan deletionResult) deletionResult {
	t.Helper()

	select {
	case result := <-done:
		return result
	case <-f.context.Done():
		t.Fatal("Book deletion did not finish")
		return deletionResult{}
	}
}
