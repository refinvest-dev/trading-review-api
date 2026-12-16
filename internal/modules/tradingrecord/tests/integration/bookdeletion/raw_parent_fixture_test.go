package bookdeletion_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

// setupRawUnderBook composes the Raw-only admission fixture with the Book
// deletion Worker fixture in one database.
func setupRawUnderBook(t *testing.T) fixture {
	t.Helper()

	f := setupRawAdmission(t)
	f.installRunInventory(t, "record-run-guard.sql")
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")

	return f
}

// withBookPrimaryData installs the Book purge projection after the Raw-only
// fixture. The Raw-only fixture owns the read-grant table, so the projection
// reuses it instead of declaring and seeding its own.
func (f fixture) withBookPrimaryData(t *testing.T) {
	t.Helper()

	sql := primaryDataFixture
	start := strings.Index(sql, "CREATE TABLE trading_artifact_read_grants (")
	if start < 0 {
		t.Fatal("primary-data fixture no longer declares the read grant table")
	}
	end := strings.Index(sql[start:], ");")
	if end < 0 {
		t.Fatal("primary-data fixture read grant table is not terminated")
	}
	sql = sql[:start] + sql[start+end+len(");"):]

	const grants = "INSERT INTO trading_artifact_read_grants SELECT import_session_id,id FROM trading_source_artifacts;"
	if !strings.Contains(sql, grants) {
		t.Fatal("primary-data fixture no longer seeds read grants")
	}
	f.exec(t, strings.Replace(sql, grants, "", 1))
}

func (f fixture) admitBookAfterRaw(t *testing.T) {
	t.Helper()

	if _, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, requestID); err != nil {
		t.Fatal("admit Book deletion:", err)
	}
}

func TestRawUnderBookFixtureAdmitsBothRequests(t *testing.T) {
	f := setupRawUnderBook(t)
	f.admitRawForExecution(t)
	f.admitBookAfterRaw(t)
	f.withBookPrimaryData(t)

	f.assertRawCondition(t, `
SELECT count(*)=2 FROM trading_deletion_requests WHERE id IN ($1,$2) AND state='REQUESTED'`, rawRequestID, requestID)
}

// A Book block that commits after the Raw-only admission must not stop the
// Raw-only request, including the object phase whose locator the Book also
// captured. This is the precondition of the parent dependency design.
func TestRawArtifactContinuesToCompletionAfterTheBookIsBlocked(t *testing.T) {
	f := setupRawUnderBook(t)
	execute := f.rawExecution(t)
	f.withKeyColumns(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)
	f.admitBookAfterRaw(t)
	f.assertRawCondition(t, `
SELECT (SELECT status FROM trading_books WHERE id=9223372036854775807)='DELETION_PENDING'
   AND (SELECT status FROM trading_accounts WHERE id=9223372036854775806)='ACTIVE'
   AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND artifact_id=201 AND object_key=$2)`,
		requestID, rawOriginalKey)

	f.proveAfterAdmission(t, execute)
	f.removeAfterProof(t, execute)
	lease := f.claimRaw(t, execute)
	if result, err := execute.VerifyRawKeys(f.context, lease); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("keys were not recorded under a blocked Book: %v, %v", result, err)
	}
	lease = f.claimRaw(t, execute)
	if done, err := execute.Complete(f.context, lease); err != nil || !done {
		t.Fatalf("Raw-only did not complete under a blocked Book: %v, %v", done, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT state FROM trading_deletion_requests WHERE id=$1)='COMPLETED'
   AND (SELECT state FROM trading_deletion_requests WHERE id=$2)='REQUESTED'`, rawRequestID, requestID)
}

// rawUnderBlockedBook admits the Raw-only request first and then the Book, and
// installs the Book purge projection.
func rawUnderBlockedBook(t *testing.T) fixture {
	t.Helper()

	f := setupRawUnderBook(t)
	f.withKeyColumns(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)
	f.admitBookAfterRaw(t)
	f.withBookPrimaryData(t)

	return f
}

// Where the Book request stopped when it was driven through its real steps.
type bookStage string

const (
	stageRuntime   bookStage = "waiting for COMPUTE_RUNTIME"
	stageCopies    bookStage = "waiting for TEMPORARY_COPIES"
	stageStorage   bookStage = "waiting for RAW storage"
	stageFinishing bookStage = "waiting for completion"
	stageCompleted bookStage = "completed"
)

// driveBook runs the Book request through its real steps to completion. The Compute and temporary copy proofs are seeded because
// their own evidence is verified by other tests; the Raw-only dependency is not.
func driveBook(t *testing.T, f fixture) bookStage {
	t.Helper()

	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if err != nil {
		t.Fatal("verify runtime:", err)
	}
	if result != bookdelete.ComputeRuntimeRecorded {
		return stageRuntime
	}

	lease = reclaimCancellation(t, f, worker)
	copies, err := worker.VerifyTemporaryCopies(f.context, lease)
	if err != nil {
		t.Fatal("verify temporary copies:", err)
	}
	if copies != bookdelete.TemporaryCopiesRecorded {
		return stageCopies
	}

	started, err := worker.BeginPrimaryPurge(f.context, reclaimCancellation(t, f, worker))
	if err != nil || started == nil {
		t.Fatalf("enter primary purge: %v, %v", started != nil, err)
	}
	if purged, err := worker.PurgePrimary(f.context, *started); purged != bookdelete.PrimaryPurgeRecorded || err != nil {
		t.Fatalf("primary purge: %v, %v", purged, err)
	}
	f.assertRawCondition(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)
   AND EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`, requestID)

	return finishBook(t, f, worker)
}

// finishBook removes the captured Objects, records Raw storage and completes the
// request. The storage adapter reports every captured Object as absent.
func finishBook(t *testing.T, f fixture, worker *deletion.BookWorker) bookStage {
	t.Helper()

	next, err := worker.Claim(f.context, testLease)
	if err != nil || next == nil {
		t.Fatalf("claim after primary purge: %v", err)
	}
	lease, err := worker.BeginObjectPurge(f.context, *next)
	if err != nil || lease == nil {
		t.Fatalf("enter object purge: %v, %v", lease != nil, err)
	}

	current := *lease
	for range 4 {
		result, err := worker.ProcessRawObject(f.context, current, absentRawObject)
		if err != nil {
			t.Fatal("process Raw object:", err)
		}
		if result == bookdelete.CopyNoWork {
			break
		}
		current = claimRawObjectPhase(t, f, worker)
	}

	recorded, err := worker.VerifyRawStorage(f.context, current)
	if err != nil {
		t.Fatal("verify Raw storage:", err)
	}
	if recorded != bookdelete.RawStorageRecorded {
		return stageStorage
	}

	done, err := worker.Complete(f.context, claimRawObjectPhase(t, f, worker))
	if err != nil {
		t.Fatal("complete Book deletion:", err)
	}
	if !done {
		return stageFinishing
	}
	f.assertRawCondition(t, `
SELECT state='COMPLETED' AND completed_at IS NOT NULL FROM trading_deletion_requests WHERE id=$1`, requestID)

	return stageCompleted
}

func (f fixture) assertBookStage(t *testing.T, want bookStage) {
	t.Helper()

	if got := driveBook(t, f); got != want {
		t.Fatalf("Book stopped at %q, want %q", got, want)
	}
}

// completeRaw drives the admitted Raw-only request through every phase.
func (f fixture) completeRaw(t *testing.T) {
	t.Helper()

	execute := f.rawExecution(t)
	f.proveAfterAdmission(t, execute)
	f.removeAfterProof(t, execute)
	if result, err := execute.VerifyRawKeys(f.context, f.claimRaw(t, execute)); err != nil || result != artifactdelete.CheckpointRecorded {
		t.Fatalf("keys were not recorded: %v, %v", result, err)
	}
	if done, err := execute.Complete(f.context, f.claimRaw(t, execute)); err != nil || !done {
		t.Fatalf("Raw-only did not complete: %v, %v", done, err)
	}
}

func TestBookWaitsForARawArtifactRequestThatIsNotComplete(t *testing.T) {
	t.Run("requested", func(t *testing.T) {
		rawUnderBlockedBook(t).assertBookStage(t, stageRuntime)
	})
	t.Run("copies proven", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.proveAfterAdmission(t, f.rawExecution(t))

		f.assertBookStage(t, stageRuntime)
	})
}

func TestBookFollowsACompletedRawArtifactRequest(t *testing.T) {
	t.Run("completed after the Book was blocked", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.completeRaw(t)

		f.assertBookStage(t, stageCompleted)
	})
	t.Run("completed before the Book was blocked", func(t *testing.T) {
		f := setupRawUnderBook(t)
		f.withKeyColumns(t)
		f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
		f.admitRawForExecution(t)
		f.completeRaw(t)
		f.admitBookAfterRaw(t)
		f.withBookPrimaryData(t)

		f.assertBookStage(t, stageCompleted)
	})
}

const failRaw = `
UPDATE trading_deletion_requests SET state='FAILED',failure_code='DELETION_PARTIALLY_COMPLETED',
    execution_lease_token=NULL,execution_lease_expires_at=NULL WHERE id=$1`

// remediateRaw adds a remediation of the failed Raw-only request.
func (f fixture) remediateRaw(t *testing.T, state string, checkpoints int) {
	t.Helper()

	const id = rawRequestID - 7
	// The shared fixture indexes every request of a target; only originals are unique.
	f.exec(t, `
DROP INDEX trading_deletion_original_scope_uq;
CREATE UNIQUE INDEX trading_deletion_original_scope_uq
    ON trading_deletion_requests(owner_member_id,target_type,target_id) WHERE remediation_of IS NULL`)
	f.exec(t, `
CREATE TEMP TABLE remediation AS SELECT * FROM trading_deletion_requests WHERE id=`+itoa(rawRequestID)+`;
UPDATE remediation SET id=`+itoa(id)+`,remediation_of=`+itoa(rawRequestID)+`,state='`+state+`',
    updated_at=now(),completed_at=CASE WHEN '`+state+`'='COMPLETED' THEN now() END,failure_code=NULL;
INSERT INTO trading_deletion_requests SELECT * FROM remediation;
DROP TABLE remediation`)
	f.exec(t, `
INSERT INTO trading_deletion_checkpoints(request_id,component,verified_at)
SELECT r.id,c.component,r.updated_at FROM trading_deletion_requests r,unnest($2::text[]) AS c(component) WHERE r.id=$1`,
		id, []string{"COMPUTE_RUNTIME", "TEMPORARY_COPIES", "RAW_OBJECTS", "RAW_KEYS"}[:checkpoints])
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestBookNeedsACompleteRemediationOfAFailedRawArtifactRequest(t *testing.T) {
	t.Run("failed without remediation", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.exec(t, failRaw, rawRequestID)

		f.assertBookStage(t, stageRuntime)
	})
	t.Run("remediation still running", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.exec(t, failRaw, rawRequestID)
		f.remediateRaw(t, "PURGING_OBJECTS", 2)

		f.assertBookStage(t, stageRuntime)
	})
	t.Run("completed remediation without all components", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.exec(t, failRaw, rawRequestID)
		f.remediateRaw(t, "COMPLETED", 3)

		f.assertBookStage(t, stageRuntime)
	})
	t.Run("completed remediation", func(t *testing.T) {
		f := rawUnderBlockedBook(t)
		f.exec(t, failRaw, rawRequestID)
		f.remediateRaw(t, "COMPLETED", 4)

		f.assertBookStage(t, stageCompleted)
	})
}

// A captured task without a locator is accepted only with the Raw-only proof of
// that same Artifact. Damaging the state or checkpoints of the child is already
// rejected by the earlier rechecks, so this moves the proof to another Artifact
// as the Book enters its object phase.
func TestBookKeepsAnUnknownLocatorWithoutTheRawArtifactProof(t *testing.T) {
	f := setupRawUnderBook(t)
	f.withKeyColumns(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
	f.admitRawForExecution(t)
	f.completeRaw(t)
	f.admitBookAfterRaw(t)
	f.withBookPrimaryData(t)
	f.exec(t, `
CREATE FUNCTION move_raw_proof() RETURNS trigger LANGUAGE plpgsql AS $move$
BEGIN
    UPDATE trading_deletion_requests SET target_id=202 WHERE id=`+itoa(rawRequestID)+`;
    RETURN NEW;
END $move$;
CREATE TRIGGER move_raw_proof AFTER UPDATE OF state ON trading_deletion_requests
    FOR EACH ROW WHEN (NEW.requested_scope='BOOK_SUBTREE' AND NEW.state='PURGING_OBJECTS')
    EXECUTE FUNCTION move_raw_proof()`)

	f.assertBookStage(t, stageStorage)
}
