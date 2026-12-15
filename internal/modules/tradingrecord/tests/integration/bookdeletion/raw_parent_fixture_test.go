package bookdeletion_test

import (
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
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

	if _, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID); err != nil {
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
