package bookdeletion_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const (
	ownerID   = "9007199254740993"
	bookID    = "9223372036854775807"
	accountID = int64(9223372036854775806)
	requestID = int64(9223372036854775805)
	// SHA-256 of the Kotlin requestFingerprint framing for this Book ID.
	legacyFingerprint = "8b6aff1da964a353afded5a949349ef35a30d64a31937d2421e18f4065f59ed4"
)

type fixture struct {
	context context.Context
	db      postgres.Database
	module  *tradingrecord.Module
	runner  *database.Runner
}

func setup(t *testing.T) fixture {
	t.Helper()
	db := accountbook.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)

	// Subset of Core migrations V1/V2/V13/V17 consumed by the Record participant.
	_, err := db.Pool.Exec(ctx, `
CREATE TABLE trading_idempotency (
    owner_member_id bigint NOT NULL REFERENCES members(id), operation_id varchar(80) NOT NULL,
    request_key varchar(128) NOT NULL, payload_fingerprint char(64) NOT NULL, resource_id bigint,
    PRIMARY KEY (owner_member_id, operation_id, request_key)
);
CREATE TABLE trading_deletion_requests (
    id bigint PRIMARY KEY, owner_member_id bigint NOT NULL REFERENCES members(id),
    target_type text NOT NULL, target_id bigint NOT NULL, requested_scope text NOT NULL,
    deletion_generation bigint NOT NULL, state text NOT NULL,
    account_count bigint NOT NULL, book_count bigint NOT NULL, import_session_count bigint NOT NULL, artifact_count bigint NOT NULL,
    ledger_revision_count bigint NOT NULL, analysis_run_count bigint NOT NULL, reprocessing_run_count bigint NOT NULL,
    count_snapshot_status text NOT NULL DEFAULT 'LEGACY_PARTIAL',
    revoked_at timestamptz NOT NULL, requested_at timestamptz NOT NULL, updated_at timestamptz NOT NULL,
    backup_purge_due_at timestamptz NOT NULL, completed_at timestamptz, failure_code text
);
CREATE TABLE trading_deletion_checkpoints (
    request_id bigint NOT NULL REFERENCES trading_deletion_requests(id),
    component text NOT NULL, verified_at timestamptz NOT NULL, PRIMARY KEY (request_id, component)
);`)
	if err != nil {
		t.Fatal("Book deletion fixture:", err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("Book deletion transaction cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}

	return fixture{context: ctx, db: db, module: module, runner: runner}
}

func (f fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.Pool.Exec(f.context, query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) seedLegacyReceipt(t *testing.T) {
	t.Helper()
	f.exec(t, `
INSERT INTO trading_deletion_requests (
    id, owner_member_id, target_type, target_id, requested_scope, deletion_generation, state,
    account_count, book_count, import_session_count, artifact_count, ledger_revision_count, analysis_run_count,
    reprocessing_run_count, revoked_at, requested_at, updated_at, backup_purge_due_at, completed_at
) VALUES ($1, $2::text::bigint, 'TRADING_BOOK', $3::text::bigint, 'BOOK_SUBTREE', 1, 'PURGING_OBJECTS',
          0, 1, 2, 4, 1, 1, 0, now(), now(), now(), now() + interval '30 days', NULL);`, requestID, ownerID, bookID)
	f.exec(t, `INSERT INTO trading_idempotency VALUES ($1::text::bigint, 'deleteTradingBook', 'legacy', $2, $3)`,
		ownerID, legacyFingerprint, requestID)
	f.exec(t, `INSERT INTO trading_deletion_checkpoints
SELECT id, 'PRIMARY_DATA', requested_at FROM trading_deletion_requests WHERE id=$1`, requestID)
}

func (f fixture) replay(cmd bookdelete.Command) (*bookdelete.Receipt, error) {
	var receipt *bookdelete.Receipt
	err := f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
		var err error
		receipt, err = f.module.BindBookDeletion(scope).Replay(ctx, cmd)
		return err
	})
	return receipt, err
}

func (f fixture) target(owner, book string) (bookdelete.Target, error) {
	var target bookdelete.Target
	err := f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
		var err error
		target, err = f.module.BindBookDeletion(scope).LockTarget(ctx, owner, book)
		return err
	})
	return target, err
}

func TestReplayUsesStoredReceiptAfterRootPurge(t *testing.T) {
	f := setup(t)
	f.seedLegacyReceipt(t)
	f.exec(t, `DELETE FROM trading_books WHERE id=$1::text::bigint`, bookID)
	f.exec(t, `DELETE FROM trading_accounts WHERE id=$1`, accountID)

	cmd := bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"}
	before, err := f.replay(cmd)
	if err != nil || before == nil || before.State != "PURGING_OBJECTS" || before.ID != requestID ||
		before.Affected.SnapshotStatus != "LEGACY_PARTIAL" || before.Affected.ImportSessions != 2 ||
		before.Affected.AnalysisRuns != 1 || !reflect.DeepEqual(before.VerifiedComponents, []string{"PRIMARY_DATA"}) {
		t.Fatalf("legacy receipt not preserved: %+v, %v", before, err)
	}

	// A later retained state is returned with the same intent and counts.
	f.exec(t, `UPDATE trading_deletion_requests SET state='FAILED', completed_at=NULL,
failure_code='DELETION_PARTIALLY_COMPLETED', updated_at=now() WHERE id=$1`, requestID)
	after, err := f.replay(cmd)
	if err != nil || after == nil || after.ID != before.ID || after.Generation != before.Generation ||
		after.Affected != before.Affected || !after.RequestedAt.Equal(before.RequestedAt) || after.State != "FAILED" ||
		after.FailureCode == nil || *after.FailureCode != "DELETION_PARTIALLY_COMPLETED" {
		t.Fatalf("current receipt not returned: %+v, %v", after, err)
	}
}

func TestReplayReturnsCompletedReceipt(t *testing.T) {
	f := setup(t)
	f.seedLegacyReceipt(t)
	f.exec(t, `INSERT INTO trading_deletion_checkpoints
SELECT r.id, c.component, r.requested_at FROM trading_deletion_requests r
CROSS JOIN (VALUES ('DERIVED_RESULTS'), ('RAW_OBJECTS'), ('RAW_KEYS'), ('TEMPORARY_COPIES'), ('COMPUTE_RUNTIME')) c(component)
WHERE r.id=$1`, requestID)
	f.exec(t, `UPDATE trading_deletion_requests SET state='COMPLETED', completed_at=now(), updated_at=now() WHERE id=$1`, requestID)
	f.exec(t, `DELETE FROM trading_books WHERE id=$1::text::bigint`, bookID)

	receipt, err := f.replay(bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"})
	if err != nil || receipt == nil || receipt.State != "COMPLETED" || receipt.CompletedAt == nil ||
		receipt.ID != requestID || len(receipt.VerifiedComponents) != 6 {
		t.Fatalf("completed receipt not returned: %+v, %v", receipt, err)
	}
}

func TestReplayErrorsAndUnclaimedKey(t *testing.T) {
	f := setup(t)
	f.seedLegacyReceipt(t)
	cmd := bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"}

	for _, tc := range []struct {
		cmd  bookdelete.Command
		want error
	}{
		{cmd: bookdelete.Command{OwnerID: ownerID, BookID: "302", Key: "legacy"}, want: bookdelete.ErrConflict},
		{cmd: bookdelete.Command{OwnerID: "9007199254740994", BookID: bookID, Key: "legacy"}},
		{cmd: bookdelete.Command{OwnerID: ownerID, BookID: "09223372036854775807", Key: "legacy"}, want: bookdelete.ErrInvalidArgument},
		{cmd: bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy key"}, want: bookdelete.ErrInvalidKey},
		{cmd: bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "new"}},
	} {
		if receipt, err := f.replay(tc.cmd); receipt != nil || !errors.Is(err, tc.want) {
			t.Fatalf("unexpected replay result: %+v, %v", receipt, err)
		}
	}

	for _, query := range []string{
		`UPDATE trading_deletion_requests SET requested_scope='RAW_ONLY'`,
		`UPDATE trading_deletion_requests SET requested_scope='BOOK_SUBTREE',owner_member_id=9007199254740994`,
		`UPDATE trading_idempotency SET resource_id=NULL`,
	} {
		f.exec(t, query)
		if receipt, err := f.replay(cmd); receipt != nil || !errors.Is(err, bookdelete.ErrIntegrity) {
			t.Fatalf("corrupt receipt accepted: %+v, %v", receipt, err)
		}
	}

	var keys int
	if err := f.db.Pool.QueryRow(f.context, `SELECT count(*) FROM trading_idempotency`).Scan(&keys); err != nil || keys != 1 {
		t.Fatalf("replay changed key namespace: %d, %v", keys, err)
	}
}

func TestLockTargetAllowsArchiveAndProtectsScope(t *testing.T) {
	f := setup(t)
	for _, accountStatus := range []string{"ACTIVE", "ARCHIVED"} {
		f.exec(t, `UPDATE trading_accounts SET status=$1 WHERE id=$2`, accountStatus, accountID)
		for _, bookStatus := range []string{"ACTIVE", "ARCHIVED"} {
			f.exec(t, `UPDATE trading_books SET status=$1 WHERE id=$2::text::bigint`, bookStatus, bookID)
			target, err := f.target(ownerID, bookID)
			if err != nil || target.AccountID != accountID || target.Generation != 0 {
				t.Fatalf("%s/%s rejected: %+v, %v", accountStatus, bookStatus, target, err)
			}
		}
	}
	if _, err := f.target(ownerID, "302"); !errors.Is(err, bookdelete.ErrNotFound) {
		t.Fatalf("foreign Book not hidden: %v", err)
	}
	f.exec(t, `UPDATE trading_accounts SET status='DELETION_PENDING', deletion_generation=1 WHERE id=$1`, accountID)
	if _, err := f.target(ownerID, bookID); !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("blocked parent permitted: %v", err)
	}
	f.exec(t, `DELETE FROM trading_books WHERE id=$1::text::bigint`, bookID)
	f.exec(t, `INSERT INTO trading_deleted_resources VALUES ($1::text::bigint, 'TRADING_BOOK', $2::text::bigint, $3)`,
		ownerID, bookID, requestID)
	if _, err := f.target(ownerID, bookID); !errors.Is(err, bookdelete.ErrDeleted) {
		t.Fatalf("retained tombstone missed: %v", err)
	}
	if _, err := f.module.BindBookDeletion(nil).LockTarget(f.context, ownerID, bookID); !errors.Is(err, bookdelete.ErrUnavailable) {
		t.Fatalf("missing transaction used a pool fallback: %v", err)
	}
}
