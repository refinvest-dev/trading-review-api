package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
)

const retentionCleared = "retention_status='DELETED',object_key=NULL,wrapped_dek=NULL,key_version=NULL,filename=NULL,deleted_at=clock_timestamp()"

var capturedOriginal = "objects/" + artifactCopyHash("RAW:101:TRADE_HISTORY") + "/" + rawCopyObjectID

// liveRaw is an Account with one Book whose two originals still exist.
func liveRaw(t *testing.T) fixture {
	t.Helper()

	f := setupRawUnderBook(t)
	f.installAccountAdmission(t)
	f.withKeyColumns(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, capturedOriginal)

	return f
}

// changeRawAfter changes Artifact 201 as soon as a request records the component,
// so the change lands between two real steps of the deletion.
func (f fixture) changeRawAfter(t *testing.T, component, change string) {
	t.Helper()
	f.exec(t, `
CREATE FUNCTION change_raw_after_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE trading_source_artifacts SET `+change+` WHERE id=201;
    RETURN NULL;
END $$;
CREATE TRIGGER change_raw_after_checkpoint AFTER INSERT ON trading_deletion_checkpoints
FOR EACH ROW WHEN (NEW.component='`+component+`') EXECUTE FUNCTION change_raw_after_checkpoint()`)
}

func TestParentCompletesWhenRetentionClearsAnOriginalAfterAdmission(t *testing.T) {
	for _, component := range []string{"COMPUTE_RUNTIME", "TEMPORARY_COPIES"} {
		t.Run("Book/after "+component, func(t *testing.T) {
			f := liveRaw(t)
			f.changeRawAfter(t, component, retentionCleared)
			f.admitBookAfterRaw(t)
			f.withBookPrimaryData(t)

			f.assertBookStage(t, stageCompleted)
			f.requireCapturedOriginalVerified(t, requestID)
		})
		t.Run("Account/after "+component, func(t *testing.T) {
			f := liveRaw(t)
			f.changeRawAfter(t, component, retentionCleared)

			f.assertAccountStage(t, stageAccountDone)
			f.requireCapturedOriginalVerified(t, accountRequestID)
		})
	}
}

// A leftover at the captured locator is tolerated by the copy step and removed by
// the raw step, which still names the exact file.
func TestParentRemovesTheCapturedOriginalAfterRetentionClearedTheRow(t *testing.T) {
	skipWithoutWorkspaceLocks(t)

	for _, root := range []string{"Core", "Go"} {
		prepare := func(t *testing.T) (fixture, string) {
			f := liveRaw(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=203`, rawOriginalKey)
			f.changeRawAfter(t, "COMPUTE_RUNTIME", retentionCleared)
			core, native := prepareRawDeleteRoots(t, false)
			leftover := filepath.Join(map[string]string{"Core": core, "Go": native}[root], capturedOriginal)
			writeSessionCopyFile(t, leftover, "fixture")
			purge, closeFiles, err := recorddeletion.PrepareRawObjectPurge(core, native, sessionCopyStorageID)
			if err != nil {
				t.Fatal("prepare raw object purge:", err)
			}
			t.Cleanup(closeFiles)
			f.purgeRaw = purge

			return f, leftover
		}

		t.Run("Book/"+root, func(t *testing.T) {
			f, leftover := prepare(t)
			f.admitBookAfterRaw(t)
			f.withBookPrimaryData(t)

			f.assertBookStage(t, stageCompleted)
			requireRemovedFile(t, leftover)
		})
		t.Run("Account/"+root, func(t *testing.T) {
			f, leftover := prepare(t)

			f.assertAccountStage(t, stageAccountDone)
			requireRemovedFile(t, leftover)
		})
	}
}

func TestParentCopyStepAcceptsARowClearedAfterAdmission(t *testing.T) {
	skipWithoutWorkspaceLocks(t)

	for _, root := range []string{"Core", "Go"} {
		prepare := func(t *testing.T) (string, bookdelete.PurgeArtifactCopy) {
			core, native := prepareRawDeleteRoots(t, false)
			base := map[string]string{"Core": core, "Go": native}[root]
			writeSessionCopyFile(t, filepath.Join(base, capturedOriginal), "fixture")
			unknown := filepath.Join(filepath.Dir(filepath.Join(base, capturedOriginal)), publishingCopyID)
			writeSessionCopyFile(t, unknown, "fixture")
			purge, closeFiles, err := recorddeletion.PrepareArtifactCopyPurge(core, native, sessionCopyStorageID)
			if err != nil {
				t.Fatal("prepare artifact copy purge:", err)
			}
			t.Cleanup(closeFiles)

			return unknown, purge
		}
		check := func(t *testing.T, unknown string, process func() (bookdelete.CopyResult, error)) {
			t.Helper()
			if result, err := process(); result != bookdelete.CopyPending || err != nil {
				t.Fatalf("unknown original was not detected: %v, %v", result, err)
			}
			requireCopyFile(t, unknown)
			if err := os.Remove(unknown); err != nil {
				t.Fatal(err)
			}
			if result, err := process(); result != bookdelete.CopyAbsent || err != nil {
				t.Fatalf("captured original blocked the copy step: %v, %v", result, err)
			}
			requireCopyFile(t, filepath.Join(filepath.Dir(unknown), rawCopyObjectID))
		}

		t.Run("Book/"+root, func(t *testing.T) {
			f := artifactCopyFixture(t, capturedOriginal)
			worker, _ := claimRuntimePlan(t, f)
			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, requestID)
			markSessionCopyVerified(t, f)
			f.exec(t, "UPDATE trading_source_artifacts SET "+retentionCleared+" WHERE id=201")
			unknown, purge := prepare(t)

			check(t, unknown, func() (bookdelete.CopyResult, error) {
				return worker.ProcessArtifactCopy(f.context, nextSessionCopyClaim(t, f, worker), purge)
			})
		})
		t.Run("Account/"+root, func(t *testing.T) {
			f := accountCopyFixture(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, capturedOriginal)
			worker, _ := startAccountNormalization(t, f)
			f.exec(t, `UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE id=$1`, accountRequestID)
			f.seedAccountItemProofs(t)
			f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=NULL WHERE request_id=$1 AND scope_type='RAW_SLOT'`, accountRequestID)
			f.exec(t, "UPDATE trading_source_artifacts SET "+retentionCleared+" WHERE id=201")
			unknown, purge := prepare(t)
			effects := unexpectedBookCopies(t)
			effects.Artifact = purge

			check(t, unknown, func() (bookdelete.CopyResult, error) {
				f.exec(t, `UPDATE trading_deletion_requests SET next_attempt_at='-infinity' WHERE id=$1`, accountRequestID)
				return worker.ProcessInternalBookCopy(f.context, f.claimAccount(t, worker), accountdelete.InternalBook{ID: internalBookID}, effects)
			})
		})
	}
}

func TestParentRejectsAnUnexplainedLocatorChangeAfterAdmission(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cleared bool
		change  string
	}{
		{"locator lost", false, "object_key=NULL"},
		{"locator replaced", false, "object_key='other-raw'"},
		{"replaced on a deleted row", true, "object_key='other-raw'"},
		{"not deleted", true, "retention_status='DELETION_FAILED'"},
		{"wrapped key left", true, `wrapped_dek='\x01'`},
		{"key version left", true, "key_version='k1'"},
		{"no deletion time", true, "deleted_at=NULL"},
		{"infinite deletion time", true, "deleted_at='-infinity'"},
		{"future deletion time", true, "deleted_at=clock_timestamp()+interval '1 hour'"},
	} {
		change := func(t *testing.T, f fixture) {
			if tc.cleared {
				f.exec(t, "UPDATE trading_source_artifacts SET "+retentionCleared+" WHERE id=201")
			}
			f.exec(t, "UPDATE trading_source_artifacts SET "+tc.change+" WHERE id=201")
		}

		t.Run("Book/"+tc.name, func(t *testing.T) {
			f := liveRaw(t)
			f.admitBookAfterRaw(t)
			worker, lease := claimRuntimePlan(t, f)
			seedTemporaryCopyProofs(t, f)
			change(t, f)

			if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || !errors.Is(err, bookdelete.ErrIntegrity) {
				t.Fatalf("unexplained locator change was accepted: %v, %v", result, err)
			}

			f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=NULL WHERE request_id=$1 AND scope_type='RAW_SLOT' AND artifact_role='TRADE_HISTORY'`, requestID)
			purge := func(context.Context, bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
				t.Error("unexplained locator reached storage")
				return bookdelete.CopyPending, nil
			}
			if _, err := worker.ProcessArtifactCopy(f.context, lease, purge); !errors.Is(err, bookdelete.ErrIntegrity) {
				t.Fatalf("copy step accepted an unexplained locator change: %v", err)
			}
		})
		t.Run("Account/"+tc.name, func(t *testing.T) {
			f := liveRaw(t)
			worker, lease := startAccountNormalization(t, f)
			f.seedAccountItemProofs(t)
			change(t, f)

			if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || !errors.Is(err, accountdelete.ErrIntegrity) {
				t.Fatalf("unexplained locator change was accepted: %v, %v", result, err)
			}
		})
	}
}

// Retention may clear the row of a Raw-only request that is still running. The
// parent keeps waiting for that request instead of failing on the locator.
func TestParentWaitsForRawArtifactRequestWhenRetentionClearsTheRow(t *testing.T) {
	prepare := func(t *testing.T) fixture {
		f := liveRaw(t)
		f.admitRawForExecution(t)

		return f
	}

	t.Run("Book", func(t *testing.T) {
		f := prepare(t)
		f.admitBookAfterRaw(t)
		worker, lease := claimRuntimePlan(t, f)
		seedTemporaryCopyProofs(t, f)
		f.exec(t, "UPDATE trading_source_artifacts SET "+retentionCleared+" WHERE id=201")

		if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesPending || err != nil {
			t.Fatalf("Book did not wait for the Raw-only request: %v, %v", result, err)
		}
	})
	t.Run("Account", func(t *testing.T) {
		f := prepare(t)
		worker, lease := startAccountNormalization(t, f)
		f.seedAccountItemProofs(t)
		f.exec(t, "UPDATE trading_source_artifacts SET "+retentionCleared+" WHERE id=201")

		assertAccountCopiesPending(t, f, worker, lease)
	})
}

// The Raw-only terminal transition leaves the same row as retention cleanup.
func TestBookCopyStepFollowsARawArtifactRequestCompletedAfterAdmission(t *testing.T) {
	f := rawUnderBlockedBook(t)
	f.completeRaw(t)
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	f.exec(t, `UPDATE trading_deletion_copy_tasks SET verified_at=NULL WHERE request_id=$1 AND scope_type='RAW_SLOT' AND artifact_role='TRADE_HISTORY'`, requestID)

	purge := func(_ context.Context, target bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
		if target.ArtifactID != 201 || target.ObjectKey != rawOriginalKey {
			t.Errorf("unexpected copy target: %+v", target)
		}
		return bookdelete.CopyAbsent, nil
	}
	if result, err := worker.ProcessArtifactCopy(f.context, lease, purge); result != bookdelete.CopyAbsent || err != nil {
		t.Fatalf("copy step did not follow the completed Raw-only request: %v, %v", result, err)
	}
}

func (f fixture) requireCapturedOriginalVerified(t *testing.T, request int64) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT t.object_key=$2 AND t.verified_at>p.verified_at
FROM trading_deletion_object_tasks t
JOIN trading_deletion_checkpoints p ON p.request_id=t.request_id AND p.component='TEMPORARY_COPIES'
WHERE t.request_id=$1 AND t.artifact_id=201`, request, capturedOriginal)
}

func (f fixture) rawPurge() bookdelete.PurgeRawObject {
	if f.purgeRaw != nil {
		return f.purgeRaw
	}
	return absentRawObject
}

func requireRemovedFile(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatalf("captured original remains: %v", err)
	}
}

func skipWithoutWorkspaceLocks(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("Core workspace locking is supported on Linux and Windows")
	}
}
