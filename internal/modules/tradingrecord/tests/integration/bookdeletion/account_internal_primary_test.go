package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountInternalBookPrimaryRemovesOwnedRowsAndKeepsProof(t *testing.T) {
	f, worker, lease := prepareAccountInternalPrimary(t, true)
	if result, err := worker.PurgeInternalBookPrimary(f.context, lease); err != nil || result != bookdelete.PrimaryPurgeRecorded {
		t.Fatalf("internal Book purge did not commit: %v, %v", result, err)
	}
	next := f.claimAccount(t, worker)
	if next.Phase != lease.Phase || next.Version != lease.Version+1 || next.Token == lease.Token {
		t.Fatal("primary purge did not release the lease")
	}
	if result, err := worker.PurgeInternalBookPrimary(f.context, next); err != nil || result != bookdelete.PrimaryPurgeAlreadyRecorded {
		t.Fatalf("replay after Book removal did not confirm DB absence: %v, %v", result, err)
	}
	if current := requireAccountPrimaryEntry(t, f, worker, next); current != next {
		t.Fatal("resuming the primary phase changed the lease")
	}
	if result, err := worker.PurgePrimary(f.context, next); err != nil || result != bookdelete.PrimaryPurgeUnconfirmed {
		t.Fatalf("Account root purge skipped remaining Object and key work: %v, %v", result, err)
	}
	f.requireLiveAccountWithoutPrimaryData(t)
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2)
AND EXISTS (SELECT 1 FROM trading_books WHERE id=302 AND latest_ledger_revision_id IS NOT NULL)
AND (SELECT array_agg(id)='{102}' FROM trading_import_sessions)
AND (SELECT array_agg(id)='{202}' FROM trading_source_artifacts)
AND (SELECT count(*)=1 FROM trading_ledger_revisions)
AND (SELECT count(*)=1 FROM trading_normalization_staged_items)
AND (SELECT count(*)=1 FROM trading_artifact_read_grants)
AND (SELECT count(*)=1 FROM trading_ledger_allocations)
AND (SELECT count(*)=1 FROM trading_source_evidence_snapshots)
AND (SELECT count(*)=1 AND bool_and(status='PENDING') FROM trading_normalization_ack_dispatches
    WHERE run_id='00000000-0000-0000-0000-000000000301')
AND (SELECT count(*)=2 AND bool_and(account_generation=1) AND count(DISTINCT verified_at)=1
    FROM trading_account_deletion_book_primary WHERE request_id=$1)
AND EXISTS (SELECT 1 FROM trading_account_deletion_book_primary WHERE request_id=$1 AND book_id=401 AND book_generation=2)
AND EXISTS (SELECT 1 FROM trading_account_deletion_revision_books WHERE request_id=$1
    AND revision_id='00000000-0000-0000-0000-000000000501' AND book_id=9223372036854775807 AND session_id=101)
AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1
    AND artifact_id=201 AND object_key='fixture-raw' AND verified_at IS NULL)
AND (SELECT count(*)=2 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_type='TRADING_BOOK')
AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_type='TRADING_IMPORT_SESSION' AND target_id=101)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE target_type='TRADING_BOOK')`)

	f.exec(t, `DELETE FROM trading_account_deletion_book_primary WHERE request_id=$1 AND book_id=401`, accountRequestID)
	if result, err := worker.PurgeInternalBookPrimary(f.context, next); result != bookdelete.PrimaryPurgeUnconfirmed ||
		!errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("incomplete Book proof was accepted: %v, %v", result, err)
	}
}

func TestAccountInternalBookPrimaryKeepsIndependentBookEvidence(t *testing.T) {
	f, bookWorker, bookLease := prepareBookCompletion(t)
	if completed, err := bookWorker.Complete(f.context, bookLease); err != nil || !completed {
		t.Fatalf("complete independent Book: %v, %v", completed, err)
	}
	f.installAccountAdmission(t)
	insertEmptyInternalBook(t, f)
	worker, lease := startAccountNormalization(t, f)
	if _, err := worker.VerifyBookDependency(f.context, lease, bookLease.BookID); err != nil {
		t.Fatal(err)
	}
	lease = certifyAccountPrimaryDataInputs(t, f, worker, lease)
	if result, err := worker.PurgeInternalBookPrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("mixed primary purge did not commit: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2)
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND (SELECT array_agg(book_id)='{401}' FROM trading_account_deletion_book_primary WHERE request_id=$1)
AND EXISTS (SELECT 1 FROM trading_account_deletion_book_proofs WHERE request_id=$1 AND book_id=9223372036854775807)
AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE target_type='TRADING_BOOK'
    AND target_id=9223372036854775807 AND deletion_request_id=9223372036854775805)
AND (SELECT count(*)=6 FROM trading_deletion_checkpoints WHERE request_id=9223372036854775805)`)
}

func TestAccountInternalBookPrimaryRollsBackOnInvalidEvidenceOrFailure(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		want      error
	}{
		{"changed locator", `UPDATE trading_source_artifacts SET object_key='changed' WHERE id=201`, accountdelete.ErrIntegrity},
		{"late Reprocessing work", `INSERT INTO trading_reprocessing_account_deletion_tasks
SELECT request_id,123,9223372036854775807 FROM trading_reprocessing_account_deletion_worksets`, accountdelete.ErrIntegrity},
		{"proof insert", `ALTER TABLE trading_account_deletion_book_primary ADD CHECK (false)`, accountdelete.ErrUnavailable},
		{"Book delete suppressed", `
CREATE FUNCTION keep_internal_book() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END; $$;
CREATE TRIGGER fixture_keeps_book BEFORE DELETE ON trading_books FOR EACH ROW EXECUTE FUNCTION keep_internal_book()`, accountdelete.ErrIntegrity},
		{"lease expiry after delete", `
CREATE FUNCTION expire_internal_primary_lease() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE target_id=OLD.account_id;
    RETURN OLD;
END; $$;
CREATE TRIGGER fixture_expires_lease AFTER DELETE ON trading_books FOR EACH ROW EXECUTE FUNCTION expire_internal_primary_lease()`, accountdelete.ErrLeaseLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareAccountInternalPrimary(t, false)
			f.exec(t, tc.sql)
			if result, err := worker.PurgeInternalBookPrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed ||
				!errors.Is(err, tc.want) {
				t.Fatalf("failed internal purge exposed progress: %v, %v", result, err)
			}
			f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING')
AND EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2 AND latest_ledger_revision_id IS NOT NULL)
AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND active_normalization_run_id IS NOT NULL)
AND EXISTS (SELECT 1 FROM trading_normalization_result_staging WHERE run_id='00000000-0000-0000-0000-000000000301')
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND execution_lease_token IS NOT NULL
    AND execution_lease_expires_at>statement_timestamp())
AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_book_primary WHERE request_id=$1)
AND NOT EXISTS (SELECT 1 FROM trading_account_deletion_revision_books WHERE request_id=$1)
AND NOT EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_type='TRADING_BOOK')`)
		})
	}
}

func TestAccountInternalBookPrimaryRecoversLostCommit(t *testing.T) {
	f, worker, lease := prepareAccountInternalPrimary(t, false)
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

	result, err := bindFixture(t, f.context, interrupted).accountWorker(t).PurgeInternalBookPrimary(f.context, lease)
	if result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("unknown COMMIT exposed a confirmed internal purge: %v, %v", result, err)
	}
	next := f.claimAccount(t, worker)
	if result, err := worker.PurgeInternalBookPrimary(f.context, next); result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
		t.Fatalf("new claim did not recover the committed internal purge: %v, %v", result, err)
	}
}

func prepareAccountInternalPrimary(t *testing.T, secondBook bool) (fixture, *deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	f := accountCopyFixture(t)
	f.exec(t, primaryDataFixture)
	if secondBook {
		insertEmptyInternalBook(t, f)
	}
	worker, lease := startAccountNormalization(t, f)
	seedAccountRuntimeProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("record Compute checkpoint: %v, %v", result, err)
	}
	lease = recordAccountCopyCheckpoint(t, f, worker, f.claimAccount(t, worker))
	return f, worker, requireAccountPrimaryEntry(t, f, worker, lease)
}

func insertEmptyInternalBook(t *testing.T, f fixture) {
	t.Helper()
	f.exec(t, `
INSERT INTO trading_books (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,
    settlement_asset,review_timezone,status,created_at,updated_at,deletion_generation)
VALUES (401,$1,9007199254740993,'BINANCE','empty Book','LINEAR_PERPETUAL','ONE_WAY',
    'USDT','UTC','ARCHIVED',now(),now(),2)`, accountID)
}
