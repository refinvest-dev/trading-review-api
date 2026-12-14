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

func TestAccountCompletionCommitsFullReceiptAndSurvivesReclaim(t *testing.T) {
	for _, scope := range []string{"empty", "independent", "internal"} {
		t.Run(scope, func(t *testing.T) {
			f, worker, lease := prepareAccountCompletion(t, scope)
			if next, err := worker.BeginObjectPurge(f.context, lease); next != nil || err != nil {
				t.Fatalf("live Account advanced past primary purge: %+v, %v", next, err)
			}
			lease = purgeAccountForCompletion(t, f, worker, lease)
			started := enterAccountObjectPurge(t, f, worker, lease)

			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`,
				accountRequestID)
			resumed := f.claimAccount(t, worker)
			if resumed.Phase != started.Phase || resumed.Version != started.Version || resumed.Token == started.Token {
				t.Fatal("retained Account was not reclaimed in object purge")
			}
			if done, err := worker.Complete(f.context, started); done || !errors.Is(err, accountdelete.ErrLeaseLost) {
				t.Fatalf("expired token closed the request: %v, %v", done, err)
			}
			if done, err := worker.Complete(f.context, resumed); !done || err != nil {
				t.Fatalf("Account was not completed: %v, %v", done, err)
			}
			if next, err := worker.Claim(f.context, time.Minute); next != nil || err != nil {
				t.Fatalf("terminal request was claimed: %+v, %v", next, err)
			}

			receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, 0)
			if err != nil || receipt.ID != accountRequestID || receipt.State != "COMPLETED" ||
				receipt.CompletedAt == nil || !receipt.CompletedAt.Equal(receipt.UpdatedAt) ||
				receipt.BackupPurgeDueAt.Sub(*receipt.CompletedAt) != 720*time.Hour ||
				!slices.Equal(receipt.VerifiedComponents, []string{
					"COMPUTE_RUNTIME", "DERIVED_RESULTS", "PRIMARY_DATA", "RAW_KEYS", "RAW_OBJECTS", "TEMPORARY_COPIES",
				}) {
				t.Fatalf("incorrect original completion receipt: %+v, %v", receipt, err)
			}
			f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=202 AND status='ACTIVE')
AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=102)
AND (SELECT count(*)=2 FROM members)
AND EXISTS (SELECT 1 FROM trading_account_controls WHERE account_id=$2)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND state='COMPLETED'
    AND failure_code IS NULL AND next_attempt_at='infinity'
    AND execution_lease_token IS NULL AND execution_lease_expires_at IS NULL)
AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1
    AND target_type='TRADING_ACCOUNT' AND target_id=$2)`)
		})
	}
}

func TestAccountCompletionRechecksRetainedAnalysisAndRollsBackFailure(t *testing.T) {
	f, worker, lease := prepareAccountCompletion(t, "internal")
	lease = purgeAccountForCompletion(t, f, worker, lease)
	lease = enterAccountObjectPurge(t, f, worker, lease)

	// Seed corrupt historical data in the disposable schema to check the final guard.
	f.exec(t, `ALTER TABLE trading_analysis_run_identities
    DROP CONSTRAINT trading_analysis_run_identiti_trading_book_id_owner_member_fkey,
    DISABLE TRIGGER trading_analysis_run_identity_guard`)
	f.exec(t, insertAnalysisIdentity, 11, ownerID, bookID)
	f.exec(t, `ALTER TABLE trading_analysis_run_identities ENABLE TRIGGER trading_analysis_run_identity_guard`)
	if done, err := worker.Complete(f.context, lease); done || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("Analysis for a removed Book was overlooked: %v, %v", done, err)
	}
	f.exec(t, "DELETE FROM trading_analysis_run_identities WHERE id=11")
	f.exec(t, `ALTER TABLE trading_deletion_requests ADD CONSTRAINT fixture_blocks_completion CHECK (state<>'COMPLETED')`)
	if done, err := worker.Complete(f.context, lease); done || !errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed completion exposed progress: %v, %v", done, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND state='PURGING_OBJECTS'
    AND execution_lease_token IS NOT NULL AND completed_at IS NULL
    AND backup_purge_due_at=requested_at+interval '720 hours')`)
	f.exec(t, `ALTER TABLE trading_deletion_requests DROP CONSTRAINT fixture_blocks_completion`)
	if done, err := worker.Complete(f.context, lease); !done || err != nil {
		t.Fatalf("rollback did not preserve the original lease: %v, %v", done, err)
	}
}

func TestAccountCompletionRequiresIndependentEvidenceAndAccountCheckpoints(t *testing.T) {
	f, worker, lease := prepareAccountCompletion(t, "independent")
	lease = purgeAccountForCompletion(t, f, worker, lease)
	f.exec(t, `
ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT fixture_blocks_account_raw_keys
CHECK (request_id=9223372036854775805 OR component<>'RAW_KEYS')`)
	if next, err := worker.BeginObjectPurge(f.context, lease); next != nil || !errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("partial checklist advanced phase: %+v, %v", next, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND state='PURGING_PRIMARY'
    AND execution_lease_token IS NOT NULL)
AND (SELECT count(*)=3 FROM trading_deletion_checkpoints WHERE request_id=$1)`)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT fixture_blocks_account_raw_keys`)
	lease = enterAccountObjectPurge(t, f, worker, lease)

	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS'`, requestID)
	if done, err := worker.Complete(f.context, lease); done || !errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		t.Fatalf("Account checkpoints replaced the original Book's evidence: %v, %v", done, err)
	}
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS'`, accountRequestID)
	if done, err := worker.Complete(f.context, lease); done || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("incomplete Account checklist was accepted: %v, %v", done, err)
	}
}

func TestAccountCompletionRecoversUnknownCommits(t *testing.T) {
	f, worker, lease := prepareAccountCompletion(t, "empty")
	lease = purgeAccountForCompletion(t, f, worker, lease)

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
	unknown := bindFixture(t, f.context, interrupted).accountWorker(t)

	if next, err := unknown.BeginObjectPurge(f.context, lease); next != nil || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("unknown entry commit exposed a lease: %+v, %v", next, err)
	}
	started := enterAccountObjectPurge(t, f, worker, lease)

	fault = nil
	if done, err := unknown.Complete(f.context, started); done || !errors.Is(err, accountdelete.ErrLeaseOutcomeUnknown) ||
		fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatalf("unknown terminal commit exposed a result: %v, %v", done, err)
	}
	receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, 0)
	if err != nil || receipt.ID != accountRequestID || receipt.State != "COMPLETED" {
		t.Fatalf("terminal result could not be recovered by the same key: %+v, %v", receipt, err)
	}
}

func TestAccountCompletionHonorsDeadlineAfterAccountRemoval(t *testing.T) {
	f, worker, lease := prepareAccountCompletion(t, "internal")
	lease = purgeAccountForCompletion(t, f, worker, lease)
	lease = enterAccountObjectPurge(t, f, worker, lease)
	f.exec(t, `
WITH expired AS (
    UPDATE trading_deletion_requests SET requested_at=clock_timestamp()-interval '25 hours' WHERE id=$1
    RETURNING id,requested_at
)
UPDATE trading_deletion_worksets w SET captured_at=expired.requested_at FROM expired WHERE w.request_id=expired.id`,
		accountRequestID)
	if done, err := worker.Complete(f.context, lease); done || !errors.Is(err, accountdelete.ErrExecutionDeadline) {
		t.Fatalf("late completion was accepted: %v, %v", done, err)
	}
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='DERIVED_RESULTS'`, accountRequestID)
	if result, err := worker.Defer(f.context, lease, time.Second); err != nil || !result.Failed {
		t.Fatalf("deadline could not end the retained request: %+v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND state='FAILED'
    AND execution_lease_token IS NULL AND completed_at IS NULL
    AND failure_code='DELETION_PARTIALLY_COMPLETED')
AND (SELECT count(*)=5 FROM trading_deletion_checkpoints WHERE request_id=$1)
AND EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`)
}

func prepareAccountCompletion(t *testing.T, scope string) (fixture, *deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	switch scope {
	case "independent":
		f, worker, lease, bookID := prepareAccountDependency(t)
		if _, err := worker.VerifyBookDependency(f.context, lease, bookID); err != nil {
			t.Fatal(err)
		}
		return f, worker, certifyAccountPrimaryDataInputs(t, f, worker, lease)
	case "internal":
		f, worker, lease := prepareAccountRawStorage(t, "objects/"+rawCopyObjectID)
		if result, err := worker.ProcessInternalRawObject(f.context, lease, absentRawObject); result != bookdelete.CopyAbsent || err != nil {
			t.Fatalf("record original absence: %v, %v", result, err)
		}
		lease = f.claimAccount(t, worker)
		if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
			t.Fatalf("record raw storage checkpoints: %v, %v", result, err)
		}
		lease = f.claimAccount(t, worker)
		if result, err := worker.VerifyInternalDerivedResults(f.context, lease); result != accountdelete.DerivedRecorded || err != nil {
			t.Fatalf("record derived absence: %v, %v", result, err)
		}
		return f, worker, f.claimAccount(t, worker)
	default:
		return prepareEmptyAccountPrimaryData(t)
	}
}

func purgeAccountForCompletion(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) accountdelete.Lease {
	t.Helper()
	if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("record Account primary purge: %v, %v", result, err)
	}
	return f.claimAccount(t, worker)
}

func enterAccountObjectPurge(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) accountdelete.Lease {
	t.Helper()
	next, err := worker.BeginObjectPurge(f.context, lease)
	if err != nil || next == nil || next.Phase != accountdelete.PhasePurgingObjects ||
		next.Version != lease.Version+1 || next.Token != lease.Token || !next.ExpiresAt.Equal(lease.ExpiresAt) {
		t.Fatalf("invalid object purge entry: %+v, %v", next, err)
	}
	replayed, err := worker.BeginObjectPurge(f.context, lease)
	if err != nil || replayed == nil || *replayed != *next {
		t.Fatalf("same-token entry did not replay: %+v, %v", replayed, err)
	}
	return *next
}
