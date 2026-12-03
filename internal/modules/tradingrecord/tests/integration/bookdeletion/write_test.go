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
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/book-deletion-write.sql
var bookDeleteWriteSchema string

var freshBookDelete = bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "new-delete"}

func setupWrite(t *testing.T) fixture {
	t.Helper()
	f := setupWorkflow(t)
	f.exec(t, bookDeleteWriteSchema)

	return f
}

func (f fixture) runAdmission(withRelatedInventory bool) deletion.RunBookAdmission {
	return func(ctx context.Context, fn func(context.Context, deletion.BookParticipants) error) error {
		return f.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			participants := deletion.BookParticipants{Record: f.module.BindBookDeletion(scope)}
			if withRelatedInventory {
				participants.CaptureReprocessing = f.captureRelated(scope, "REPROCESSING")
				participants.CaptureAnalysis = f.captureRelated(scope, "ANALYSIS")
			}
			return fn(ctx, participants)
		})
	}
}

func (f fixture) captureRelated(scope *database.Scope, kind string) deletion.CaptureBookInventory {
	return func(ctx context.Context, cmd bookdelete.Command, target bookdelete.Target) (deletion.BookInventory, error) {
		var ids []int64
		err := scope.Scan(ctx, f.db.Pool, `
SELECT ARRAY(SELECT id FROM fixture_related_runs
             WHERE owner_id=$1::text::bigint AND book_id=$2 AND kind=$3 ORDER BY id)`,
			[]any{cmd.OwnerID, target.BookID, kind}, &ids)
		if err != nil {
			return deletion.BookInventory{}, err
		}

		return deletion.BookInventory{
			Count: int64(len(ids)),
			Persist: func(ctx context.Context, receipt bookdelete.Receipt) error {
				_, err := scope.Exec(ctx, f.db.Pool, `
INSERT INTO fixture_cleanup_intents (request_id,kind,run_id,generation)
SELECT $1,$2,id,$4 FROM unnest($3::bigint[]) AS run(id)`, receipt.ID, kind, ids, receipt.Generation)
				return err
			},
		}, nil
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

	var exact bool
	err = f.db.Pool.QueryRow(f.context, `
SELECT (SELECT status='DELETION_PENDING' AND deletion_generation=1 AND version=1 FROM trading_books WHERE id=$1::text::bigint)
   AND (SELECT status='ACTIVE' AND deletion_generation=0 AND version=0 FROM trading_accounts WHERE id=$2)
   AND (SELECT status='ACTIVE' AND deletion_generation=0 FROM trading_books WHERE id=302)
   AND (SELECT count(*)=1 AND min(deletion_request_id)=$3 FROM trading_deleted_resources)
   AND (SELECT count(*)=1 AND min(resource_id)=$3 AND min(payload_fingerprint)=$4 FROM trading_idempotency)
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
		bookID, accountID, requestID, legacyFingerprint).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("committed admission did not preserve exact scope and cleanup data: %t, %v", exact, err)
	}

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
	err := f.db.Pool.QueryRow(f.context, `
SELECT (SELECT status='ACTIVE' AND deletion_generation=0 AND version=0 FROM trading_books WHERE id=$1::text::bigint)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_requests)
   AND NOT EXISTS(SELECT 1 FROM trading_deleted_resources)
   AND NOT EXISTS(SELECT 1 FROM trading_idempotency)
   AND NOT EXISTS(SELECT 1 FROM trading_deletion_worksets)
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
