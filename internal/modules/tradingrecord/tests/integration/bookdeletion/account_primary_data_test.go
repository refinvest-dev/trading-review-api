package bookdeletion_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountPrimaryDataPurgesEmptyAccountAndRetainsControl(t *testing.T) {
	f, worker, lease := prepareEmptyAccountPrimaryData(t)
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("empty Account primary purge did not commit: %v, %v", result, err)
	}
	next := f.claimAccount(t, worker)
	if next.Phase != lease.Phase || next.Version != lease.Version+1 || next.Token == lease.Token {
		t.Fatal("retained Account was not reclaimed at the next version")
	}
	if result, err := worker.PurgePrimary(f.context, next); result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
		t.Fatalf("primary purge was not recoverable: %v, %v", result, err)
	}

	receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, 0)
	if err != nil || receipt.ID != accountRequestID || receipt.State != accountdelete.PhasePurgingPrimary ||
		receipt.CompletedAt != nil || receipt.Affected.Accounts != 1 || receipt.Affected.Books != 0 ||
		!slices.Equal(receipt.VerifiedComponents, []string{"COMPUTE_RUNTIME", "PRIMARY_DATA", "TEMPORARY_COPIES"}) {
		t.Fatalf("original receipt and components were not retained: %+v, %v", receipt, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=202 AND status='ACTIVE')
AND EXISTS (SELECT 1 FROM trading_books WHERE id=302 AND account_id=202)
AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=102)
AND (SELECT count(*)=2 FROM members)
AND EXISTS (SELECT 1 FROM trading_account_controls WHERE account_id=$2 AND owner_member_id=9007199254740993)
AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_id=$2
    AND target_type='TRADING_ACCOUNT')
AND EXISTS (SELECT 1 FROM trading_deletion_worksets WHERE request_id=$1)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2
    AND execution_lease_token IS NOT NULL AND state='PURGING_PRIMARY')`)

	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA'`, accountRequestID)
	if result, err := worker.PurgePrimary(f.context, next); result != bookdelete.PrimaryPurgeUnconfirmed ||
		!errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("root absence was accepted without its checkpoint: %v, %v", result, err)
	}
}

func TestAccountPrimaryDataRequiresFullIndependentBookEvidence(t *testing.T) {
	f, worker, lease, bookID := prepareAccountDependency(t)
	if _, err := worker.VerifyBookDependency(f.context, lease, bookID); err != nil {
		t.Fatal(err)
	}
	lease = certifyAccountPrimaryDataInputs(t, f, worker, lease)

	var rawKeysAt time.Time
	err := f.db.Other.QueryRow(f.context, `SELECT verified_at FROM trading_deletion_checkpoints
WHERE request_id=$1 AND component='RAW_KEYS'`, requestID).Scan(&rawKeysAt)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS'`, requestID)
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed ||
		!errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		t.Fatalf("Account reused an incomplete independent receipt: %v, %v", result, err)
	}
	f.requireLiveAccountWithoutPrimaryData(t)

	f.exec(t, `INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
VALUES ($1,'RAW_KEYS',$2)`, requestID, rawKeysAt)
	f.exec(t, `INSERT INTO trading_analysis_account_deletion_tasks (request_id,run_id,book_id) VALUES ($1,99,$2)`,
		accountRequestID, bookID)
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed ||
		!errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("unexpected Account Analysis work was ignored: %v, %v", result, err)
	}
	f.requireLiveAccountWithoutPrimaryData(t)

	f.exec(t, `DELETE FROM trading_analysis_account_deletion_tasks WHERE request_id=$1 AND run_id=99`, accountRequestID)
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("verified independent Book did not authorize Account purge: %v, %v", result, err)
	}
	next := f.claimAccount(t, worker)
	if result, err := worker.PurgePrimary(f.context, next); result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
		t.Fatalf("independent Book evidence was not recoverable after Account removal: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_account_deletion_book_proofs WHERE request_id=$1)
AND (SELECT count(*)=3 FROM trading_deletion_checkpoints WHERE request_id=$1)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=9223372036854775805 AND state='COMPLETED')
AND (SELECT count(*)=6 FROM trading_deletion_checkpoints WHERE request_id=9223372036854775805)`)
}

func TestAccountPrimaryDataWaitsForInternalBookCleanup(t *testing.T) {
	f, worker, lease := prepareAccountPrimaryEntry(t)
	lease = requireAccountPrimaryEntry(t, f, worker, lease)

	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed || err != nil {
		t.Fatalf("internal Book cleanup should keep Account purge pending: %v, %v", result, err)
	}
	f.requireLiveAccountWithoutPrimaryData(t)
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_books WHERE account_id=$2 AND id=9223372036854775807)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND execution_lease_token IS NOT NULL AND attempt_count=0)`)
}

func TestAccountPrimaryDataRollsBackRootRemovalOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		want      error
	}{
		{"checkpoint insert", `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'PRIMARY_DATA')`, accountdelete.ErrUnavailable},
		{"suppressed root delete", `
CREATE FUNCTION keep_purged_account() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END; $$;
CREATE TRIGGER fixture_keeps_account BEFORE DELETE ON trading_accounts FOR EACH ROW EXECUTE FUNCTION keep_purged_account()`, accountdelete.ErrIntegrity},
		{"lease expiry after delete", `
CREATE FUNCTION expire_account_purge_lease() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()
    WHERE target_id=OLD.id AND target_type='TRADING_ACCOUNT';
    RETURN OLD;
END; $$;
CREATE TRIGGER fixture_expires_lease AFTER DELETE ON trading_accounts FOR EACH ROW EXECUTE FUNCTION expire_account_purge_lease()`, accountdelete.ErrLeaseLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareEmptyAccountPrimaryData(t)
			f.exec(t, tc.sql)
			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, tc.want) {
				t.Fatalf("failed purge exposed progress: %v, %v", result, err)
			}
			f.requireLiveAccountWithoutPrimaryData(t)
			if current := requireAccountPrimaryEntry(t, f, worker, lease); current != lease {
				t.Fatal("rollback did not restore the original lease")
			}
		})
	}
}

func TestAccountPrimaryDataRecoversUnknownCommitAndCanFailAtDeadline(t *testing.T) {
	f, worker, lease := prepareEmptyAccountPrimaryData(t)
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

	result, err := bindFixture(t, f.context, interrupted).accountWorker(t).PurgePrimary(f.context, lease)
	if result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("unknown COMMIT exposed a confirmed purge: %v, %v", result, err)
	}
	// Advance the original request age while retaining the committed evidence.
	f.exec(t, `
WITH expired AS (
    UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '25 hours' WHERE id=$1
    RETURNING id,requested_at
)
UPDATE trading_deletion_worksets w SET captured_at=expired.requested_at FROM expired WHERE w.request_id=expired.id`, accountRequestID)
	next := f.claimAccount(t, worker)
	if result, err := worker.PurgePrimary(f.context, next); result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
		t.Fatalf("retained purge could not be read after the original deadline: %v, %v", result, err)
	}
	if result, err := worker.Defer(f.context, next, time.Second); err != nil || !result.Failed {
		t.Fatalf("retained Account request did not close at its original deadline: %+v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND state='FAILED' AND execution_lease_token IS NULL)
AND EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`)
}

func prepareEmptyAccountPrimaryData(t *testing.T) (fixture, *deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	f := accountCopyFixture(t)
	f.exec(t, `
DELETE FROM trading_normalization_dispatches WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_attempts WHERE run_id='00000000-0000-0000-0000-000000000301';
DELETE FROM trading_normalization_runs WHERE trading_book_id=9223372036854775807;
DELETE FROM trading_ledger_revisions WHERE trading_book_id=9223372036854775807;
DELETE FROM trading_source_artifacts WHERE import_session_id=101;
DELETE FROM trading_import_sessions WHERE id=101;
DELETE FROM trading_books WHERE id=9223372036854775807`)
	worker, lease := startAccountNormalization(t, f)
	return f, worker, certifyAccountPrimaryDataInputs(t, f, worker, lease)
}

func certifyAccountPrimaryDataInputs(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) accountdelete.Lease {
	t.Helper()
	if result, err := worker.CheckLegacyResultSpool(f.context, lease, absentLegacySpool); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("record shared spool: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("record Compute checkpoint: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("record copy checkpoint: %v, %v", result, err)
	}
	return requireAccountPrimaryEntry(t, f, worker, f.claimAccount(t, worker))
}

func (f fixture) requireLiveAccountWithoutPrimaryData(t *testing.T) {
	t.Helper()
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING')
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND state='PURGING_PRIMARY')
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`)
}
