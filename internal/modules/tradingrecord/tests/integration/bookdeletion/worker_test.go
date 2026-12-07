package bookdeletion_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const testLease = 30 * time.Second

func setupBookWorker(t *testing.T) fixture {
	t.Helper()

	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	admit := f.runtimeAdmission(t)
	if _, err := admit(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("admit Book deletion:", err)
	}

	return f
}

func (f fixture) bookWorker(t *testing.T) *deletion.BookWorker {
	t.Helper()

	worker, err := bootstrap.NewBookDeletionWorker(f.db.Pool, f.runner)
	if err != nil {
		t.Fatal("prepare Book Worker:", err)
	}

	return worker
}

func TestBookWorkerClaimsOnceAndResumesFromPersistedCheckpoints(t *testing.T) {
	f := setupBookWorker(t)
	worker := f.bookWorker(t)
	first, err := worker.Claim(f.context, testLease)
	if err != nil || first == nil || first.RequestID != requestID || first.Generation != 1 ||
		first.Phase != "REQUESTED" || first.Version != 0 || first.Token[6]>>4 != 4 {
		t.Fatalf("unexpected initial claim (lease present: %t): %v", first != nil, err)
	}
	if checkpoints, err := worker.LoadCheckpoints(f.context, *first); err != nil || len(checkpoints) != 0 {
		t.Fatalf("unexpected first checkpoints: %v, %v", checkpoints, err)
	}

	other := f
	other.db.Pool = f.db.Other
	worker = bindFixture(t, f.context, other.db).bookWorker(t)
	if repeated, err := worker.Claim(f.context, testLease); err != nil || repeated != nil {
		t.Fatalf("another Worker took an active lease (lease present: %t): %v", repeated != nil, err)
	}

	f.exec(t, `
UPDATE trading_deletion_requests
SET state='PURGING_OBJECTS', version=1, updated_at=clock_timestamp(),
    execution_lease_expires_at=clock_timestamp()-interval '1 second'
WHERE id=$1`, requestID)
	f.exec(t, `
INSERT INTO trading_deletion_checkpoints
SELECT id, c.component, updated_at FROM trading_deletion_requests
CROSS JOIN (VALUES ('PRIMARY_DATA'),('COMPUTE_RUNTIME')) c(component) WHERE id=$1`, requestID)
	f.exec(t, `
DELETE FROM trading_ledger_revisions WHERE import_session_id=101;
DELETE FROM trading_source_artifacts WHERE import_session_id=101;
DELETE FROM trading_normalization_dispatches WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_attempts WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_runs WHERE import_session_id=101;
DELETE FROM trading_import_sessions WHERE id=101;
DELETE FROM trading_books WHERE id=9223372036854775807;`)

	second, err := worker.Claim(f.context, testLease)
	if err != nil || second == nil || second.RequestID != first.RequestID || second.Generation != first.Generation ||
		second.Phase != "PURGING_OBJECTS" || second.Version != 1 || second.Token == first.Token {
		t.Fatalf("unexpected resumed claim (lease present: %t): %v", second != nil, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, *first); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("previous claim could load progress: %v", err)
	}

	checkpoints, err := worker.LoadCheckpoints(f.context, *second)
	if err != nil || !slices.Equal(checkpoints, []string{"COMPUTE_RUNTIME", "PRIMARY_DATA"}) {
		t.Fatalf("lost checkpoints on restart after the Book was removed: %v, %v", checkpoints, err)
	}

	forged := *second
	forged.Version++
	if _, err := worker.LoadCheckpoints(f.context, forged); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("wrong version loaded progress: %v", err)
	}
	f.exec(t, `
UPDATE trading_deletion_checkpoints c SET verified_at=d.requested_at-interval '1 second'
FROM trading_deletion_requests d WHERE d.id=$1 AND c.request_id=d.id AND c.component='PRIMARY_DATA'`, requestID)
	if _, err := worker.LoadCheckpoints(f.context, *second); !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("inconsistent checkpoint time was accepted: %v", err)
	}

	f.exec(t, `UPDATE trading_deletion_requests
SET execution_lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, requestID)
	if _, err := worker.LoadCheckpoints(f.context, *second); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("expired lease could load progress: %v", err)
	}
}

func TestBookWorkerSkipsLockedRequestAndOnlyOneConcurrentClaimSucceeds(t *testing.T) {
	f := setupBookWorker(t)
	worker := f.bookWorker(t)
	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.context) }()

	if _, err := tx.Exec(f.context, `SELECT id FROM trading_deletion_requests WHERE id=$1 FOR UPDATE`, requestID); err != nil {
		t.Fatal(err)
	}
	if lease, err := worker.Claim(f.context, testLease); err != nil || lease != nil {
		t.Fatalf("locked work did not yield an empty claim (lease present: %t): %v", lease != nil, err)
	}
	if err := tx.Rollback(f.context); err != nil {
		t.Fatal(err)
	}

	const workers = 6
	type claim struct {
		lease *bookdelete.Lease
		err   error
	}
	ready := make(chan struct{})
	results := make(chan claim, workers)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			<-ready
			lease, err := worker.Claim(f.context, testLease)
			results <- claim{lease: lease, err: err}
		})
	}
	close(ready)
	group.Wait()
	close(results)

	claimed := 0
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.lease != nil {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("one durable request yielded %d claims", claimed)
	}
}

func TestBookWorkerDoesNotClaimLegacyOrOutOfScopeRequests(t *testing.T) {
	f := setupBookWorker(t)
	worker := f.bookWorker(t)
	tests := []struct {
		name    string
		hold    string
		restore string
	}{
		{"not due", "next_attempt_at='infinity'", "next_attempt_at='-infinity'"},
		{"terminal", "state='COMPLETED'", "state='REQUESTED'"},
		{"raw scope", "requested_scope='RAW_ONLY'", "requested_scope='BOOK_SUBTREE'"},
		{"legacy coverage", "legacy_coverage_unknown=true", "legacy_coverage_unknown=false"},
		{"legacy counts", "count_snapshot_status='LEGACY_PARTIAL'", "count_snapshot_status='REQUEST_TIME_SNAPSHOT'"},
		{"wrong binding", "reprocessing_run_count=1", "reprocessing_run_count=0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f.exec(t, "UPDATE trading_deletion_requests SET "+tc.hold+" WHERE id=$1", requestID)
			lease, err := worker.Claim(f.context, testLease)
			f.exec(t, "UPDATE trading_deletion_requests SET "+tc.restore+" WHERE id=$1", requestID)
			if err != nil || lease != nil {
				t.Fatalf("ineligible request was not skipped (lease present: %t): %v", lease != nil, err)
			}
		})
	}

	f.exec(t, `DELETE FROM trading_reprocessing_book_deletion_worksets WHERE request_id=$1`, requestID)
	if lease, err := worker.Claim(f.context, testLease); err != nil || lease != nil {
		t.Fatalf("missing Go workset was not skipped (lease present: %t): %v", lease != nil, err)
	}
}

func TestBookWorkerDoesNotUseAnUnconfirmedClaim(t *testing.T) {
	f := setupBookWorker(t)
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
	worker := bindFixture(t, f.context, interrupted).bookWorker(t)

	lease, err := worker.Claim(f.context, testLease)
	if lease != nil || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
		t.Fatalf("unconfirmed claim escaped its transaction (lease present: %t): %v", lease != nil, err)
	}
	if fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatal("COMMIT response loss was not exercised")
	}

	worker = f.bookWorker(t)
	if lease, err := worker.Claim(f.context, testLease); err != nil || lease != nil {
		t.Fatalf("unconfirmed claim did not fence until expiry (lease present: %t): %v", lease != nil, err)
	}
	f.exec(t, `UPDATE trading_deletion_requests
SET execution_lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, requestID)
	if lease, err := worker.Claim(f.context, testLease); err != nil || lease == nil || lease.RequestID != requestID {
		t.Fatalf("unconfirmed claim did not recover after expiry (lease present: %t): %v", lease != nil, err)
	}
}
