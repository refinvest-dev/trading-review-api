package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestAccountInternalRawStorageRemovesOriginalAndRecordsBothProofs(t *testing.T) {
	for _, tc := range []struct {
		name, locator string
		native        bool
	}{
		{"Core flat", "objects/" + rawCopyObjectID, false},
		{"Go scoped", "objects/" + artifactCopyHash("RAW:101:TRADE_HISTORY") + "/" + rawCopyObjectID, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareAccountRawStorage(t, tc.locator)
			core, native := prepareRawDeleteRoots(t, false)
			root := core
			if tc.native {
				root = native
			}
			target := filepath.Join(root, tc.locator)
			foreign := filepath.Join(root, "objects", publishingCopyID)
			writeSessionCopyFile(t, target, "fixture")
			writeSessionCopyFile(t, foreign, "fixture")
			purge, closeFiles, err := recorddeletion.PrepareRawObjectPurge(core, native, sessionCopyStorageID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeFiles)

			requireAccountRawPending(t, f, worker, lease)
			if result, err := worker.ProcessInternalRawObject(f.context, lease, purge); result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("original absence was not recorded: %v, %v", result, err)
			}
			if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Fatalf("captured original still exists: %v", err)
			}
			requireCopyFile(t, foreign)

			lease = f.claimAccount(t, worker)
			if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
				t.Fatalf("raw storage checkpoints did not commit: %v, %v", result, err)
			}
			next := f.claimAccount(t, worker)
			if next.Token == lease.Token || next.Version != lease.Version+1 || next.Phase != accountdelete.PhasePurgingPrimary {
				t.Fatal("raw verification did not return the primary lease")
			}
			if result, err := worker.VerifyInternalRawStorage(f.context, next); result != bookdelete.RawStorageAlreadyRecorded || err != nil {
				t.Fatalf("checkpoints were not recovered: %v, %v", result, err)
			}
			f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING')
AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND artifact_id=201 AND verified_at IS NOT NULL)
AND (SELECT count(*)=2 AND count(DISTINCT verified_at)=1 FROM trading_deletion_checkpoints
    WHERE request_id=$1 AND component IN ('RAW_OBJECTS','RAW_KEYS'))
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component IN ('PRIMARY_DATA','DERIVED_RESULTS'))`)
		})
	}
}

func TestAccountInternalRawStorageProtectsSharedAndUnknownLocators(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareAccountRawStorage(t, locator)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=202`, strings.ToUpper(locator))
	if result, err := worker.ProcessInternalRawObject(f.context, lease, unexpectedRawPurge(t)); result != bookdelete.CopyPending || err != nil {
		t.Fatalf("shared locator was not deferred: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND target_id=$2 AND attempt_count=0
    AND next_attempt_at>statement_timestamp() AND execution_lease_token IS NULL)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)

	unknown, unknownWorker, unknownLease := prepareAccountRawStorage(t, nil)
	if result, err := unknownWorker.ProcessInternalRawObject(unknown.context, unknownLease, unexpectedRawPurge(t)); result != bookdelete.CopyNoWork || err != nil {
		t.Fatalf("unknown locator was processed: %v, %v", result, err)
	}
	requireAccountRawPending(t, unknown, unknownWorker, unknownLease)
}

func TestAccountInternalRawStorageRechecksAuthorityAndLocatorAfterIO(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		want         error
	}{
		{"locator changed", "UPDATE trading_deletion_object_tasks SET object_key='other' WHERE request_id=$1", accountdelete.ErrIntegrity},
		{"lease expired", "UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1", accountdelete.ErrLeaseLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locator := "objects/" + rawCopyObjectID
			f, worker, lease := prepareAccountRawStorage(t, locator)
			result, err := worker.ProcessInternalRawObject(f.context, lease, func(ctx context.Context, target bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
				if target.ObjectKey != locator {
					t.Fatal("wrong original")
				}
				if _, err := f.db.Other.Exec(ctx, `SELECT account_id FROM trading_account_controls WHERE account_id=$1 FOR UPDATE NOWAIT`,
					accountID); err != nil {
					t.Fatal("storage ran under a live Account lock:", err)
				}
				f.exec(t, tc.change, accountRequestID)
				return bookdelete.CopyAbsent, nil
			})
			if result != bookdelete.CopyNoWork || !errors.Is(err, tc.want) {
				t.Fatalf("stale proof was persisted: %v, %v", result, err)
			}
			f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND verified_at IS NOT NULL)`)
		})
	}
}

func TestAccountInternalRawStorageRollsBackBothCheckpoints(t *testing.T) {
	f, worker, lease := prepareAccountRawStorage(t, "objects/"+rawCopyObjectID)
	if result, err := worker.ProcessInternalRawObject(f.context, lease, absentRawObject); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("record Object proof: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=202`, "objects/"+rawCopyObjectID)
	requireAccountRawPending(t, f, worker, lease)
	f.exec(t, "UPDATE trading_source_artifacts SET object_key='foreign-raw' WHERE id=202")

	f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT fixture_denies_raw_keys CHECK (component<>'RAW_KEYS')`)
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStoragePending ||
		!errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed key insert exposed a partial result: %v, %v", result, err)
	}
	f.requireNoAccountRawCheckpoints(t)
	f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT fixture_denies_raw_keys`)
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
		t.Fatalf("rollback did not preserve the lease: %v, %v", result, err)
	}
}

func TestAccountInternalRawStorageReconfirmsFileAfterProofRollback(t *testing.T) {
	locator := "objects/" + rawCopyObjectID
	f, worker, lease := prepareAccountRawStorage(t, locator)
	core, native := prepareRawDeleteRoots(t, false)
	target := filepath.Join(core, locator)
	writeSessionCopyFile(t, target, "fixture")
	purge, closeFiles, err := recorddeletion.PrepareRawObjectPurge(core, native, sessionCopyStorageID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFiles)

	f.exec(t, `ALTER TABLE trading_deletion_object_tasks ADD CONSTRAINT fixture_denies_proof CHECK (verified_at IS NULL)`)
	if result, err := worker.ProcessInternalRawObject(f.context, lease, purge); result != bookdelete.CopyNoWork ||
		!errors.Is(err, accountdelete.ErrUnavailable) {
		t.Fatalf("failed DB write exposed a confirmed removal: %v, %v", result, err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("fixture did not remove the file before the failed DB write: %v", err)
	}
	requireAccountRawPending(t, f, worker, lease)

	f.exec(t, `ALTER TABLE trading_deletion_object_tasks DROP CONSTRAINT fixture_denies_proof`)
	if result, err := worker.ProcessInternalRawObject(f.context, lease, purge); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("already absent file was not recoverable: %v, %v", result, err)
	}
}

func TestAccountInternalRawStorageRejectsMissingObjectTask(t *testing.T) {
	f, worker, lease := prepareAccountRawStorage(t, "objects/"+rawCopyObjectID)
	f.exec(t, `DELETE FROM trading_deletion_object_tasks WHERE request_id=$1`, accountRequestID)
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStoragePending ||
		!errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("missing original task looked like an empty scope: %v, %v", result, err)
	}
	f.requireNoAccountRawCheckpoints(t)
}

func TestAccountInternalRawStorageRequiresIndependentBookKeys(t *testing.T) {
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
		t.Fatalf("record internal DB proof: %v, %v", result, err)
	}
	lease = f.claimAccount(t, worker)
	var rawKeysAt time.Time
	err := f.db.Other.QueryRow(f.context, `SELECT verified_at FROM trading_deletion_checkpoints
WHERE request_id=$1 AND component='RAW_KEYS'`, requestID).Scan(&rawKeysAt)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='RAW_KEYS'`, requestID)
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStoragePending ||
		!errors.Is(err, accountdelete.ErrBookProofUnconfirmed) {
		t.Fatalf("Account accepted incomplete independent raw evidence: %v, %v", result, err)
	}
	f.requireNoAccountRawCheckpoints(t)
	f.exec(t, `INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at) VALUES ($1,'RAW_KEYS',$2)`, requestID, rawKeysAt)
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
		t.Fatalf("empty internal scope and verified Book keys did not commit: %v, %v", result, err)
	}
}

func prepareAccountRawStorage(t *testing.T, locator any) (fixture, *deletion.AccountWorker, accountdelete.Lease) {
	t.Helper()
	f := accountCopyFixture(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, locator)
	f.exec(t, primaryDataFixture)
	worker, lease := startAccountNormalization(t, f)
	seedAccountRuntimeProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("record Compute proof: %v, %v", result, err)
	}
	lease = recordAccountCopyCheckpoint(t, f, worker, f.claimAccount(t, worker))
	lease = requireAccountPrimaryEntry(t, f, worker, lease)
	if result, err := worker.PurgeInternalBookPrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("record internal DB proof: %v, %v", result, err)
	}
	return f, worker, f.claimAccount(t, worker)
}

func requireAccountRawPending(t *testing.T, f fixture, worker *deletion.AccountWorker, lease accountdelete.Lease) {
	t.Helper()
	if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStoragePending || err != nil {
		t.Fatalf("incomplete raw scope was accepted: %v, %v", result, err)
	}
	f.requireNoAccountRawCheckpoints(t)
}

func (f fixture) requireNoAccountRawCheckpoints(t *testing.T) {
	t.Helper()
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='DELETION_PENDING')
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component IN ('RAW_OBJECTS','RAW_KEYS'))`)
}

func unexpectedRawPurge(t *testing.T) bookdelete.PurgeRawObject {
	t.Helper()
	return func(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
		t.Error("unverified locator reached storage")
		return bookdelete.CopyNoWork, accountdelete.ErrIntegrity
	}
}

func absentRawObject(context.Context, bookdelete.RawObjectTarget) (bookdelete.CopyResult, error) {
	return bookdelete.CopyAbsent, nil
}
