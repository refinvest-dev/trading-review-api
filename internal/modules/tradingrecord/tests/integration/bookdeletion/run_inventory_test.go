package bookdeletion_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func setupRunInventory(t *testing.T) fixture {
	t.Helper()

	f := setupWrite(t)
	f.installRunInventory(t, "record-run-guard.sql")
	return f
}

func (f fixture) installRunInventory(t *testing.T, filename string) {
	t.Helper()

	paths, ok := map[string][]string{
		"record-run-guard.sql": {"migrations/tradingrecord/0011_run_identity_guard.sql"},
		"reprocessing.sql":     {"migrations/tradingrecord/0014_reprocessing_deletion_inventory.sql"},
		// A recovery script for a database with earlier deletions, not a migration.
		"recover-parents.sql": {"engineering/sql/book-deletion-inventory/recover-parents.sql"},
		"analysis.sql": {
			"migrations/analysis/0003_run_identities_book_deletion_inventory.sql",
			"migrations/analysis/0002_session_deletion_inventory.sql",
			"migrations/analysis/0004_run_admission.sql",
			"migrations/analysis/0005_run_deletion.sql",
			"migrations/analysis/0007_input_artifacts.sql",
			"migrations/analysis/0008_input_grants.sql",
			"migrations/analysis/0009_dispatch_submission.sql",
			"migrations/analysis/0010_run_runtime_deletion.sql",
			"migrations/analysis/0011_run_polling.sql",
			"migrations/analysis/0012_result_storage.sql",
			"migrations/analysis/0015_result_pairs.sql",
		},
	}[filename]
	if !ok {
		t.Fatal("unknown Run inventory: " + filename)
	}
	// 0010 also alters the Account tables of 0001.
	if filename == "analysis.sql" {
		f.installAccountInventory(t)
	}
	for _, path := range paths {
		ddl, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, string(ddl))
	}
}

// installAccountInventory applies analysis/0001 once. Both the Analysis fixture and the Account one need it.
func (f fixture) installAccountInventory(t *testing.T) {
	t.Helper()

	var installed bool
	if err := f.db.Pool.QueryRow(f.context,
		`SELECT to_regclass('trading_analysis_account_deletion_worksets') IS NOT NULL`).Scan(&installed); err != nil {
		t.Fatal(err)
	}
	if installed {
		return
	}
	ddl, err := os.ReadFile("../../../../../../migrations/analysis/0001_account_deletion_inventory.sql")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, string(ddl))
}

func (f fixture) runtimeAdmission(t *testing.T) deletion.AdmitBookFunc {
	t.Helper()

	admit, err := bootstrap.NewBookDeletionAdmission(f.db.Pool, f.runner)
	if err != nil {
		t.Fatal(err)
	}
	return admit
}

func TestBookDeletionCapturesOwnedRunIdentities(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	f.exec(t, `
INSERT INTO trading_books
    (id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at)
SELECT 303,account_id,owner_member_id,venue,'other book',product_family,position_mode,settlement_asset,review_timezone,status,created_at,updated_at
FROM trading_books WHERE id=$1::text::bigint`, bookID)
	f.exec(t, `
INSERT INTO trading_analysis_run_identities VALUES
    (11,9007199254740993,9223372036854775807), (12,9007199254740993,9223372036854775807),
    (13,9007199254740994,302), (14,9007199254740993,303);
INSERT INTO trading_reprocessing_run_identities VALUES
    (21,9007199254740993,9223372036854775807), (22,9007199254740994,302), (23,9007199254740993,303);`)

	admit := f.runtimeAdmission(t)
	receipt, err := admit(f.context, freshBookDelete, 7, requestID)
	if err != nil || receipt.ID != requestID || receipt.Generation != 1 ||
		receipt.Affected.AnalysisRuns != 2 || receipt.Affected.ReprocessingRuns != 1 {
		t.Fatalf("Book deletion did not record the module-owned counts: %+v, %v", receipt, err)
	}

	var exact bool
	err = f.db.Other.QueryRow(f.context, `
SELECT
    (SELECT count(*)=1 AND bool_and(request_id=$1 AND owner_member_id=$2::text::bigint
        AND trading_book_id=$3::text::bigint AND deletion_generation=1 AND run_count=2)
     FROM trading_analysis_book_deletion_worksets)
    AND (SELECT array_agg(run_id ORDER BY run_id)='{11,12}' AND bool_and(request_id=$1)
         FROM trading_analysis_book_deletion_tasks)
    AND (SELECT count(*)=1 AND bool_and(request_id=$1 AND owner_member_id=$2::text::bigint
        AND trading_book_id=$3::text::bigint AND deletion_generation=1 AND run_count=1)
     FROM trading_reprocessing_book_deletion_worksets)
    AND (SELECT array_agg(run_id)='{21}' AND bool_and(request_id=$1) FROM trading_reprocessing_book_deletion_tasks)
    AND (SELECT count(*)=0 FROM fixture_cleanup_intents)
    AND (SELECT bool_and(status='ACTIVE' AND deletion_generation=0) FROM trading_books WHERE id IN (302,303))
    AND (SELECT count(*)=1 FROM trading_deletion_worksets WHERE request_id=$1)`, requestID, ownerID, bookID).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("wrong module workset or unrelated Book was changed: %t, %v", exact, err)
	}

	f.exec(t, `DELETE FROM trading_analysis_run_identities; DELETE FROM trading_reprocessing_run_identities`)
	replay, err := admit(f.context, freshBookDelete, 7, 0)
	if err != nil || !reflect.DeepEqual(receipt, replay) {
		t.Fatalf("replay changed the original counts after Run identity removal: %+v, %v", replay, err)
	}
	err = f.db.Other.QueryRow(f.context, `
SELECT (SELECT array_agg(run_id ORDER BY run_id)='{11,12}' FROM trading_analysis_book_deletion_tasks)
   AND (SELECT array_agg(run_id)='{21}' FROM trading_reprocessing_book_deletion_tasks)
   AND (SELECT deletion_generation=1 FROM trading_books WHERE id=$1::text::bigint)`, bookID).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("stored cleanup identities changed after replay: %t, %v", exact, err)
	}
}

func TestBookDeletionRequiresBothRunCatalogsAndKeepsEmptyWorksets(t *testing.T) {
	for _, tc := range []struct {
		initial string
		missing string
	}{
		{initial: "reprocessing.sql", missing: "analysis.sql"},
		{initial: "analysis.sql", missing: "reprocessing.sql"},
	} {
		t.Run(tc.missing, func(t *testing.T) {
			testMissingBookRunCatalog(t, tc.initial, tc.missing)
		})
	}
}

func testMissingBookRunCatalog(t *testing.T, initial, missing string) {
	t.Helper()

	f := setupRunInventory(t)
	f.installRunInventory(t, initial)
	admit := f.runtimeAdmission(t)

	receipt, err := admit(f.context, freshBookDelete, 7, requestID)
	if !errors.Is(err, bookdelete.ErrUnavailable) || receipt.ID != 0 {
		t.Fatalf("missing run catalog did not fail closed: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)

	f.installRunInventory(t, missing)
	receipt, err = admit(f.context, freshBookDelete, 7, requestID)
	if err != nil || receipt.ID != requestID || receipt.Affected.AnalysisRuns != 0 || receipt.Affected.ReprocessingRuns != 0 {
		t.Fatalf("available empty catalogs did not persist zero counts: %+v, %v", receipt, err)
	}

	var exact bool
	err = f.db.Other.QueryRow(f.context, `
SELECT (SELECT count(*)=1 AND min(run_count)=0 AND min(request_id)=$1 FROM trading_analysis_book_deletion_worksets)
   AND (SELECT count(*)=1 AND min(run_count)=0 AND min(request_id)=$1 FROM trading_reprocessing_book_deletion_worksets)
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_book_deletion_tasks)
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_tasks)`, requestID).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("empty captures did not retain both workset markers: %t, %v", exact, err)
	}
}

func TestBookDeletionRollsBackBothOwnedInventoriesOnAnalysisWriteFailure(t *testing.T) {
	f := setupRunInventory(t)
	f.installRunInventory(t, "reprocessing.sql")
	f.installRunInventory(t, "analysis.sql")
	f.exec(t, `
INSERT INTO trading_reprocessing_run_identities VALUES (21,9007199254740993,9223372036854775807);
INSERT INTO trading_analysis_run_identities VALUES (11,9007199254740993,9223372036854775807);
ALTER TABLE trading_analysis_book_deletion_tasks ADD CHECK (run_id<>11);`)

	admit := f.runtimeAdmission(t)
	receipt, err := admit(f.context, freshBookDelete, 7, requestID)
	if !errors.Is(err, bookdelete.ErrUnavailable) || receipt.ID != 0 {
		t.Fatalf("Analysis write failure returned a receipt: %+v, %v", receipt, err)
	}

	f.assertNoAdmission(t)
	var exact bool
	err = f.db.Other.QueryRow(f.context, `
SELECT NOT EXISTS (SELECT 1 FROM trading_analysis_book_deletion_worksets)
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_worksets)
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_book_deletion_tasks)
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_book_deletion_tasks)
   AND (SELECT count(*)=1 FROM trading_analysis_run_identities)
   AND (SELECT count(*)=1 FROM trading_reprocessing_run_identities)`).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("partial run worksets remained after rollback: %t, %v", exact, err)
	}
}
