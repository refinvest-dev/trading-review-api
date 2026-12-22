package bookdeletion_test

import (
	"context"
	_ "embed"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/bookdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/book-deletion-sources.sql
var bookDeleteSources string

//go:embed testdata/book-deletion-write.sql
var bookDeleteSeed string

var freshBookDelete = bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "new-delete"}

func setupWrite(t *testing.T) fixture {
	t.Helper()
	f := setupWorkflow(t)
	f.exec(t, bookDeleteSources)
	bookdeletion.InstallWorksets(t, f.context, f.db.Pool, "../../../../../../migrations/tradingrecord/0002_book_deletion_parents.sql")
	f.exec(t, bookDeleteSeed)

	return f
}

func (f fixture) runAdmission(withRelatedInventory bool) deletion.RunBookAdmission {
	return func(ctx context.Context, fn func(context.Context, deletion.BookParticipants) error) error {
		return f.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			participants := deletion.BookParticipants{Record: recorddeletion.BindBook(f.db.Pool, scope)}
			if withRelatedInventory {
				participants.CaptureReprocessing = bookdeletion.CaptureRelated(f.db.Pool, scope, "REPROCESSING")
				participants.CaptureAnalysis = bookdeletion.CaptureRelated(f.db.Pool, scope, "ANALYSIS")
			}
			return fn(ctx, participants)
		})
	}
}

func TestAdmitBookSavesFixedWorksetAndReplaysOriginalReceipt(t *testing.T) {
	f := setupWrite(t)
	f.exec(t, `UPDATE trading_books SET status='ARCHIVED' WHERE id=$1::text::bigint`, bookID)
	receipt, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID)
	if err != nil {
		t.Fatal(err)
	}
	want := bookdelete.AffectedResources{
		Books: 1, ImportSessions: 1, Artifacts: 1, LedgerRevisions: 1, AnalysisRuns: 2, ReprocessingRuns: 1,
		SnapshotStatus: "REQUEST_TIME_SNAPSHOT",
	}
	if receipt.ID != requestID || receipt.State != "REQUESTED" || receipt.Generation != 1 || receipt.Affected != want ||
		!receipt.RevokedAt.Equal(receipt.RequestedAt) || !receipt.UpdatedAt.Equal(receipt.RequestedAt) ||
		receipt.BackupPurgeDueAt.Sub(receipt.RequestedAt) != 30*24*time.Hour || len(receipt.VerifiedComponents) != 0 {
		t.Fatalf("unexpected admission receipt: %+v", receipt)
	}

	f.assertAdmittedWorkset(t, requestID)
	assertDeletionParent(t, f, true)

	f.exec(t, `UPDATE trading_deletion_requests SET state='CANCELLING_JOBS' WHERE id=$1`, requestID)
	replayed, err := deletion.AdmitBook(f.context, f.runAdmission(false), freshBookDelete, 7, 0)
	receipt.State = "CANCELLING_JOBS"
	if err != nil || !reflect.DeepEqual(receipt, replayed) {
		t.Fatalf("admission replay changed the receipt: %+v, %v", replayed, err)
	}

	differentKey := freshBookDelete
	differentKey.Key = "another-delete"
	_, err = deletion.AdmitBook(f.context, f.runAdmission(true), differentKey, 7, requestID+1)
	if !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("different key accepted on blocked Book: %v", err)
	}
}

func (f fixture) assertAdmittedWorkset(t *testing.T, id int64) {
	t.Helper()

	var exact bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT status='DELETION_PENDING' AND deletion_generation=1 AND version=1 FROM trading_books WHERE id=$1::text::bigint)
   AND (SELECT status='ACTIVE' AND deletion_generation=0 AND version=0 FROM trading_accounts WHERE id=$2)
   AND (SELECT status='ACTIVE' AND deletion_generation=0 FROM trading_books WHERE id=302)
   AND (SELECT count(*)=1 FROM trading_deletion_requests)
   AND EXISTS (SELECT 1 FROM trading_deletion_requests
               WHERE id=$3 AND owner_member_id=$5::text::bigint AND target_type='TRADING_BOOK' AND target_id=$1::text::bigint
                 AND requested_scope='BOOK_SUBTREE' AND state='REQUESTED' AND deletion_generation=1
                 AND count_snapshot_status='REQUEST_TIME_SNAPSHOT'
                 AND (account_count,book_count,import_session_count,artifact_count,ledger_revision_count,analysis_run_count,reprocessing_run_count)
                     =(0,1,1,1,1,2,1))
   AND (SELECT count(*)=1 FROM trading_deleted_resources)
   AND EXISTS (SELECT 1 FROM trading_deleted_resources
               WHERE owner_member_id=$5::text::bigint AND target_type='TRADING_BOOK'
                 AND target_id=$1::text::bigint AND deletion_request_id=$3)
   AND (SELECT count(*)=1 AND min(resource_id)=$3 AND min(payload_fingerprint)=$4 FROM trading_idempotency
        WHERE owner_member_id=$5::text::bigint AND operation_id='deleteTradingBook' AND request_key=$6)
   AND (SELECT count(*)=1 FROM trading_idempotency)
   AND (SELECT count(*)=1 AND min(request_id)=$3 FROM trading_deletion_worksets)
   AND (SELECT array_agg(session_id)='{101}' FROM trading_deletion_session_tasks WHERE book_id=$1::text::bigint AND account_id=$2)
   AND (SELECT array_agg(artifact_id)='{201}' AND min(object_key)='fixture-raw' AND count(verified_at)=0 FROM trading_deletion_object_tasks)
   AND (SELECT array_agg(revision_id)='{00000000-0000-0000-0000-000000000501}' AND count(verified_at)=0 FROM trading_deletion_revision_tasks)
   AND (SELECT array_agg(compute_job_id ORDER BY compute_job_id)='{current-job,older-job}'
            AND bool_and(deletion_generation=2 AND current_deletion_generation=4) FROM trading_deletion_runtime_tasks)
   AND (SELECT count(*)=1 AND min(compute_key)=repeat('a',64) FROM trading_deletion_dispatch_tasks)
   AND (SELECT array_agg(scope_type ORDER BY scope_type)='{ARTIFACT,RAW_SLOT,RUN,SESSION}' FROM trading_deletion_copy_tasks)
   AND (SELECT array_agg(run_id ORDER BY run_id)='{1,2,3}' AND bool_and(generation=1) FROM fixture_cleanup_intents)
   AND (SELECT count(*)=0 FROM trading_deletion_checkpoints)`,
		bookID, accountID, id, legacyFingerprint, ownerID, freshBookDelete.Key).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("committed admission did not preserve exact scope and cleanup data: %t, %v", exact, err)
	}
}

func TestAdmitBookRequiresBothInventoriesAndRollsBackAfterAnalysisWriteFailure(t *testing.T) {
	f := setupWrite(t)
	f.exec(t, `ALTER TABLE fixture_cleanup_intents ADD CONSTRAINT reject_analysis CHECK (kind <> 'ANALYSIS')`)

	_, err := deletion.AdmitBook(f.context, f.runAdmission(false), freshBookDelete, 7, requestID)
	if !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("missing inventory was accepted: %v", err)
	}
	f.assertNoAdmission(t)

	receipt, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "reject_analysis" || receipt.ID != 0 {
		t.Fatalf("expected an Analysis write failure: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)

	f.exec(t, `ALTER TABLE fixture_cleanup_intents DROP CONSTRAINT reject_analysis`)
	if receipt, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID); err != nil || receipt.Generation != 1 {
		t.Fatalf("original key not usable after rollback: %+v, %v", receipt, err)
	}
}

func TestAdmitBookConcurrentSameKeyPersistsOnce(t *testing.T) {
	f := setupWrite(t)
	run := f.runAdmission(true)
	type result struct {
		receipt bookdelete.Receipt
		err     error
	}

	start := make(chan struct{})
	results := make(chan result, 2)
	for _, id := range []int64{requestID, requestID + 1} {
		go func() {
			<-start
			receipt, err := deletion.AdmitBook(f.context, run, freshBookDelete, 7, id)
			results <- result{receipt, err}
		}()
	}
	close(start)

	var receipts [2]result
	for i := range receipts {
		select {
		case receipts[i] = <-results:
		case <-f.context.Done():
			t.Fatal("timed out waiting for concurrent admission")
		}
	}
	first, second := receipts[0], receipts[1]
	if first.err != nil || second.err != nil || first.receipt.ID <= 0 ||
		first.receipt.Generation != 1 || !reflect.DeepEqual(first.receipt, second.receipt) {
		t.Fatalf("concurrent calls produced different outcomes: %+v, %+v", first, second)
	}

	var once bool
	err := f.db.Pool.QueryRow(f.context, `
SELECT (SELECT count(*)=1 FROM trading_deletion_requests)
   AND (SELECT count(*)=1 FROM trading_idempotency)
   AND (SELECT count(*)=1 FROM trading_deletion_worksets)
   AND (SELECT count(*)=3 FROM fixture_cleanup_intents)`).Scan(&once)
	if err != nil || !once {
		t.Fatalf("duplicate durable effect: %t, %v", once, err)
	}
}

func TestAdmitBookDiscardsTentativeReceiptOnCommitFailure(t *testing.T) {
	f := setupWrite(t)
	f.exec(t, `
CREATE TABLE fixture_valid_generation (value bigint PRIMARY KEY);
ALTER TABLE fixture_cleanup_intents ADD CONSTRAINT require_generation
    FOREIGN KEY (generation) REFERENCES fixture_valid_generation(value) DEFERRABLE INITIALLY DEFERRED`)

	receipt, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "require_generation" ||
		errors.Is(err, database.ErrCommitUnknown) || receipt.ID != 0 {
		t.Fatalf("deferred constraint should reject commit without a receipt: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)
}

func (f fixture) assertNoAdmission(t *testing.T) {
	t.Helper()
	var clean bool
	err := f.db.Other.QueryRow(f.context, `
SELECT (SELECT status='ACTIVE' AND deletion_generation=0 AND version=0 FROM trading_books WHERE id=$1::text::bigint)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_requests)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_checkpoints)
   AND NOT EXISTS(SELECT 1 FROM trading_deleted_resources)
   AND NOT EXISTS(SELECT 1 FROM trading_idempotency)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_worksets)
   AND NOT EXISTS(SELECT 1 FROM trading_book_deletion_parents)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_session_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_object_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_revision_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_runtime_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_dispatch_tasks)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_copy_tasks)
   AND NOT EXISTS(SELECT 1 FROM fixture_cleanup_intents)`, bookID).Scan(&clean)
	if err != nil || !clean {
		t.Fatalf("failed admission persisted partial state: %t, %v", clean, err)
	}
}
