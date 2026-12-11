package bookdeletion_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestBookDeletionCompletionSavesOriginalReceipt(t *testing.T) {
	f, worker, lease := prepareBookCompletion(t)
	before, err := f.replay(freshBookDelete)
	if err != nil || before == nil {
		t.Fatalf("load original receipt: %v", err)
	}
	f.exec(t, `UPDATE trading_deletion_requests SET failure_code='DELETION_PARTIALLY_COMPLETED',attempt_count=1 WHERE id=$1`, requestID)
	// The preserved control envelope can advance independently of Book deletion.
	f.exec(t, `UPDATE trading_normalization_ack_dispatches SET status='ACKNOWLEDGED' WHERE run_id=$1`, firstRunID)

	if completed, err := worker.Complete(f.context, lease); !completed || err != nil {
		t.Fatalf("completion did not commit: %t, %v", completed, err)
	}
	after, err := f.replay(freshBookDelete)
	if err != nil || after == nil || after.CompletedAt == nil || after.State != "COMPLETED" || after.FailureCode != nil {
		t.Fatalf("load terminal receipt: %+v, %v", after, err)
	}
	if after.ID != before.ID || after.Generation != before.Generation || after.Affected != before.Affected ||
		!after.RequestedAt.Equal(before.RequestedAt) || !after.RevokedAt.Equal(before.RevokedAt) ||
		!slices.Equal(after.VerifiedComponents, before.VerifiedComponents) || len(after.VerifiedComponents) != 6 ||
		!after.CompletedAt.Equal(after.UpdatedAt) || after.BackupPurgeDueAt.Sub(*after.CompletedAt) != 30*24*time.Hour {
		t.Fatalf("completion changed original receipt or set the wrong backup deadline: %+v", after)
	}
	if completed, err := worker.Complete(f.context, lease); completed || !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("old lease could repeat completion: %t, %v", completed, err)
	}
	if next, err := worker.Claim(f.context, testLease); next != nil || err != nil {
		t.Fatalf("terminal request remained claimable: %v, %v", next, err)
	}

	var retained bool
	err = f.db.Other.QueryRow(f.context, `
SELECT r.version=$2 AND r.attempt_count=1
    AND r.execution_lease_token IS NULL AND r.execution_lease_expires_at IS NULL
    AND (SELECT count(*)=2 FROM trading_deleted_resources WHERE deletion_request_id=r.id)
    AND EXISTS (SELECT 1 FROM trading_books WHERE id=302)
    AND EXISTS (SELECT 1 FROM trading_normalization_ack_dispatches WHERE run_id=$3 AND status='ACKNOWLEDGED')
FROM trading_deletion_requests r WHERE r.id=$1`, requestID, lease.Version+1, firstRunID).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("terminal request did not retain control: %t, %v", retained, err)
	}
}

func TestBookDeletionCompletionWaitsForRawStorage(t *testing.T) {
	f, worker, lease := prepareRawObjectRequest(t, nil)
	if completed, err := worker.Complete(f.context, lease); completed || err != nil {
		t.Fatalf("missing raw evidence did not remain pending: %t, %v", completed, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
		t.Fatalf("pending completion consumed lease: %v", err)
	}
}

func TestBookDeletionCompletionRejectsIncompleteOrStaleProof(t *testing.T) {
	cases := []struct {
		name, sql string
		want      error
	}{
		{"missing primary proof", `DELETE FROM trading_deletion_checkpoints WHERE component='PRIMARY_DATA'`, bookdelete.ErrIntegrity},
		{"partial raw proof", `DELETE FROM trading_deletion_checkpoints WHERE component='RAW_KEYS'`, bookdelete.ErrIntegrity},
		{"split raw proof", `UPDATE trading_deletion_checkpoints SET verified_at=verified_at-interval '1 microsecond' WHERE component='RAW_KEYS'`, bookdelete.ErrIntegrity},
		{"lost Object evidence", `UPDATE trading_deletion_object_tasks SET verified_at=NULL`, bookdelete.ErrIntegrity},
		{"late Object adoption", `UPDATE trading_source_artifacts SET object_key='objects/` + rawCopyObjectID + `' WHERE id=202`, bookdelete.ErrIntegrity},
		{"missing Session tombstone", `DELETE FROM trading_deleted_resources WHERE target_type='TRADING_IMPORT_SESSION'`, bookdelete.ErrIntegrity},
		{"reprocessing task remains", `INSERT INTO trading_reprocessing_book_deletion_tasks SELECT request_id,123 FROM trading_reprocessing_book_deletion_worksets`, bookdelete.ErrIntegrity},
		{"Analysis verification rolls back Record", `UPDATE trading_analysis_book_deletion_worksets SET deletion_generation=deletion_generation+1`, bookdelete.ErrIntegrity},
		{"terminal SQL write fails", `ALTER TABLE trading_deletion_requests ADD CHECK (state<>'COMPLETED')`, bookdelete.ErrUnavailable},
		{"lease expired", `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()`, bookdelete.ErrLeaseLost},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareBookCompletion(t)
			f.exec(t, tc.sql)
			if completed, err := worker.Complete(f.context, lease); completed || !errors.Is(err, tc.want) {
				t.Fatalf("invalid completion returned progress: %t, %v", completed, err)
			}

			var untouched bool
			err := f.db.Other.QueryRow(f.context, `
SELECT state='PURGING_OBJECTS' AND completed_at IS NULL AND version=$2
    AND execution_lease_token IS NOT NULL AND backup_purge_due_at=requested_at + interval '720 hours'
FROM trading_deletion_requests WHERE id=$1`, requestID, lease.Version).Scan(&untouched)
			if err != nil || !untouched {
				t.Fatalf("rejected completion changed retained request: %t, %v", untouched, err)
			}
		})
	}
}

func TestBookDeletionCompletionAfterDeadlineRecordsFailure(t *testing.T) {
	f, worker, lease := prepareBookCompletion(t)
	f.exec(t, `
UPDATE trading_deletion_requests SET requested_at=requested_at-interval '24 hours',
    revoked_at=revoked_at-interval '24 hours';
UPDATE trading_deletion_worksets SET captured_at=captured_at-interval '24 hours';`)
	completed, err := worker.Complete(f.context, lease)
	var failure *bookdelete.ExecutionFailure
	if completed || !errors.Is(err, bookdelete.ErrExecutionDeadline) || !errors.As(err, &failure) || !failure.Decision.Terminal {
		t.Fatalf("request past SLA did not fail terminally: %t, %v", completed, err)
	}
	receipt, err := f.replay(freshBookDelete)
	if err != nil || receipt == nil || receipt.State != "FAILED" || receipt.CompletedAt != nil {
		t.Fatalf("past SLA request surfaced as completed: %+v, %v", receipt, err)
	}
}

func TestBookDeletionCompletionRecoversLostCommitThroughOriginalReceipt(t *testing.T) {
	f, worker, lease := prepareBookCompletion(t)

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

	completed, err := bindFixture(t, f.context, interrupted).bookWorker(t).Complete(f.context, lease)
	if completed || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
		t.Fatalf("unknown commit exposed completion: %t, %v", completed, err)
	}
	if fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatal("requested COMMIT fault was not exercised")
	}
	if completed, err := worker.Complete(f.context, lease); completed || !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("old lease could overwrite terminal receipt: %t, %v", completed, err)
	}
	receipt, err := f.replay(freshBookDelete)
	if err != nil || receipt == nil || receipt.State != "COMPLETED" || receipt.CompletedAt == nil {
		t.Fatalf("committed outcome could not be resolved through original receipt: %+v, %v", receipt, err)
	}
}

func prepareBookCompletion(t *testing.T) (fixture, *deletion.BookWorker, bookdelete.Lease) {
	t.Helper()
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareRawObjectRequest(t, &locator)
	result, err := worker.ProcessRawObject(f.context, lease, func(_ context.Context, target bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		if target.ObjectKey != locator {
			t.Fatal("completion fixture selected the wrong Object")
		}
		return bookdelete.CopyAbsent, nil
	})
	if result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("seed raw Object evidence: %v, %v", result, err)
	}
	lease = claimRawObjectPhase(t, f, worker)
	if result, err := worker.VerifyRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
		t.Fatalf("record raw storage evidence: %v, %v", result, err)
	}

	return f, worker, claimRawObjectPhase(t, f, worker)
}
