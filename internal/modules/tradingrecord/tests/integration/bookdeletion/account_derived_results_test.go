package bookdeletion_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestAccountInternalDerivedAndRawProofsGatePrimaryData(t *testing.T) {
	for _, tc := range []struct {
		name         string
		derivedFirst bool
	}{
		{"derived before raw", true},
		{"raw before derived", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := prepareAccountRawStorage(t, "objects/"+rawCopyObjectID)
			if result, err := worker.ProcessInternalRawObject(f.context, lease, absentRawObject); result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("record original absence: %v, %v", result, err)
			}
			lease = f.claimAccount(t, worker)

			recordDerived := func(lease accountdelete.Lease) accountdelete.Lease {
				t.Helper()
				if result, err := worker.VerifyInternalDerivedResults(f.context, lease); result != accountdelete.DerivedRecorded || err != nil {
					t.Fatalf("record derived absence: %v, %v", result, err)
				}
				next := f.claimAccount(t, worker)
				if result, err := worker.VerifyInternalDerivedResults(f.context, next); result != accountdelete.DerivedAlreadyRecorded || err != nil {
					t.Fatalf("recheck derived absence: %v, %v", result, err)
				}
				return next
			}
			recordRaw := func(lease accountdelete.Lease) accountdelete.Lease {
				t.Helper()
				if result, err := worker.VerifyInternalRawStorage(f.context, lease); result != bookdelete.RawStorageRecorded || err != nil {
					t.Fatalf("record raw absence: %v, %v", result, err)
				}
				return f.claimAccount(t, worker)
			}
			first, second := recordRaw, recordDerived
			if tc.derivedFirst {
				first, second = recordDerived, recordRaw
			}
			lease = first(lease)
			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed || err != nil {
				t.Fatalf("partial evidence authorized Account removal: %v, %v", result, err)
			}
			f.requireLiveAccountWithoutPrimaryData(t)

			lease = second(lease)
			f.exec(t, `ALTER TABLE trading_deletion_checkpoints ADD CONSTRAINT fixture_blocks_primary CHECK (component<>'PRIMARY_DATA')`)
			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed ||
				!errors.Is(err, accountdelete.ErrUnavailable) {
				t.Fatalf("checkpoint failure exposed a confirmed purge: %v, %v", result, err)
			}
			f.requireLiveAccountWithoutPrimaryData(t)
			f.exec(t, `ALTER TABLE trading_deletion_checkpoints DROP CONSTRAINT fixture_blocks_primary`)

			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeRecorded || err != nil {
				t.Fatalf("Account purge did not commit: %v, %v", result, err)
			}
			lease = f.claimAccount(t, worker)
			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
				t.Fatalf("Account purge did not replay from the retained proof: %v, %v", result, err)
			}
			receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, 0)
			if err != nil || receipt.State != accountdelete.PhasePurgingPrimary || receipt.CompletedAt != nil ||
				!slices.Equal(receipt.VerifiedComponents, []string{
					"COMPUTE_RUNTIME", "DERIVED_RESULTS", "PRIMARY_DATA", "RAW_KEYS", "RAW_OBJECTS", "TEMPORARY_COPIES",
				}) {
				t.Fatalf("unexpected receipt after root removal: %+v, %v", receipt, err)
			}
			f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND EXISTS (SELECT 1 FROM trading_account_controls WHERE account_id=$2)
AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=102)
AND EXISTS (SELECT 1 FROM trading_deletion_checkpoints p
    WHERE p.request_id=$1 AND p.component='PRIMARY_DATA'
      AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints c
          WHERE c.request_id=p.request_id AND c.verified_at>p.verified_at))`)

			f.exec(t, `DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='DERIVED_RESULTS'`, accountRequestID)
			if result, err := worker.PurgePrimary(f.context, lease); result != bookdelete.PrimaryPurgeUnconfirmed ||
				!errors.Is(err, accountdelete.ErrIntegrity) {
				t.Fatalf("retained Account purge accepted a missing prerequisite: %v, %v", result, err)
			}
		})
	}
}

func TestAccountInternalDerivedRejectsOutOfWindowRevisionProof(t *testing.T) {
	f, worker, lease := prepareAccountRawStorage(t, "objects/"+rawCopyObjectID)
	f.exec(t, `UPDATE trading_deletion_revision_tasks
SET verified_at=(SELECT verified_at+interval '1 second' FROM trading_deletion_checkpoints
                 WHERE request_id=$1 AND component='TEMPORARY_COPIES')
WHERE request_id=$1`, accountRequestID)

	result, err := worker.VerifyInternalDerivedResults(f.context, lease)
	if result != accountdelete.DerivedPending || !errors.Is(err, accountdelete.ErrIntegrity) {
		t.Fatalf("late revision proof was accepted: %v, %v", result, err)
	}
	f.expectAccountState(t, `
SELECT EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2)
AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='DERIVED_RESULTS')`)
}
