package bookdeletion_test

import (
	_ "embed"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/primary-data.sql
var primaryDataFixture string

func TestBookWorkerPurgesPrimaryDataAndRetainsControl(t *testing.T) {
	f, worker, lease := setupPrimaryData(t)
	// The fixture's Session table lacks the key that Core declares and the migration refers to.
	f.exec(t, `ALTER TABLE trading_import_sessions ADD UNIQUE (id, owner_member_id)`)
	postgres.InstallMigration(t, f.context, f.db.Pool, "tradingrecord/0013_import_pin_origins.sql")
	f.exec(t, `
INSERT INTO trading_import_pin_artifacts (content_sha256,content_bytes,byte_count)
VALUES (encode(sha256('shared'),'hex'),'shared',6);
INSERT INTO trading_import_pin_origins
    (session_id,owner_member_id,hash_rule_id,manifest_sha256,profile_id,approval_evidence_sha256,terms_snapshot_id,terms_sha256)
SELECT s.id,s.owner_member_id,'TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1',a.content_sha256,'profile',a.content_sha256,'terms',a.content_sha256
FROM trading_import_sessions s CROSS JOIN trading_import_pin_artifacts a WHERE s.id IN (101,102);
UPDATE trading_import_sessions SET native_pin_origin_id=id WHERE id IN (101,102)`)

	result, err := worker.PurgePrimary(f.context, lease)
	if err != nil || result != bookdelete.PrimaryPurgeRecorded {
		t.Fatalf("purge did not commit: %v, %v", result, err)
	}
	if _, err := worker.LoadCheckpoints(f.context, lease); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("purge did not release the lease: %v", err)
	}

	again, err := worker.Claim(f.context, testLease)
	if err != nil || again == nil || again.Version != lease.Version+1 || again.Phase != bookdelete.PhasePurgingPrimary {
		t.Fatalf("retained control was not claimable: %v", err)
	}
	result, err = worker.PurgePrimary(f.context, *again)
	if err != nil || result != bookdelete.PrimaryPurgeAlreadyRecorded {
		t.Fatalf("purge did not replay after the Book disappeared: %v, %v", result, err)
	}
	components, err := worker.LoadCheckpoints(f.context, *again)
	if err != nil || !slices.Equal(components, []string{"COMPUTE_RUNTIME", "PRIMARY_DATA", "TEMPORARY_COPIES"}) {
		t.Fatalf("replay changed the checkpoint set or lease: %v, %v", components, err)
	}

	receipt, err := f.runtimeAdmission(t)(f.context, freshBookDelete, 7, 0)
	if err != nil || receipt.State != bookdelete.PhasePurgingPrimary || receipt.CompletedAt != nil || receipt.Affected.ImportSessions != 1 {
		t.Fatalf("original receipt did not survive purge: %v, %v", receipt.State, err)
	}

	var exact bool
	err = f.db.Other.QueryRow(f.context, `
SELECT NOT EXISTS (SELECT 1 FROM trading_books WHERE id=r.target_id)
    AND EXISTS (SELECT 1 FROM trading_books WHERE id=302 AND latest_ledger_revision_id IS NOT NULL)
    AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='ACTIVE')
    AND (SELECT array_agg(id ORDER BY id)='{102}' FROM trading_import_sessions)
    AND (SELECT array_agg(id ORDER BY id)='{202}' FROM trading_source_artifacts)
    AND (SELECT count(*)=1 FROM trading_ledger_revisions)
    AND (SELECT count(*)=1 FROM trading_ledger_allocations)
    AND (SELECT count(*)=1 FROM trading_source_evidence_snapshots)
    AND (SELECT count(*)=1 FROM trading_artifact_read_grants)
    AND (SELECT count(*)=1 FROM trading_normalization_runs)
    AND (SELECT count(*)=1 FROM trading_normalization_staged_items)
    AND (SELECT count(*)=1 FROM trading_normalization_audit)
    AND (SELECT array_agg(session_id)='{102}' FROM trading_import_pin_origins)
    AND (SELECT count(*)=1 FROM trading_import_pin_artifacts)
    AND (SELECT count(*)=1 AND bool_and(status='PENDING' AND disposition='PERSISTED')
        FROM trading_normalization_ack_dispatches WHERE run_id=$3)
    AND (SELECT count(*)=2 FROM trading_normalization_ack_dispatches WHERE run_id<>$3)
    AND (SELECT count(*)=2 FROM trading_deleted_resources WHERE deletion_request_id=r.id)
    AND EXISTS(SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=r.id
        AND target_type='TRADING_IMPORT_SESSION' AND target_id=101)
    AND EXISTS(SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=r.id
        AND artifact_id=201 AND object_key='fixture-raw' AND verified_at IS NULL)
    AND (SELECT count(*)=2 FROM trading_deletion_runtime_tasks WHERE request_id=r.id)
    AND EXISTS (SELECT 1 FROM trading_idempotency WHERE resource_id=r.id AND operation_id='deleteTradingBook')
FROM trading_deletion_requests r WHERE r.id=$1`, requestID, accountID, firstRunID).Scan(&exact)
	if err != nil || !exact {
		t.Fatalf("unexpected retained data or control: %t, %v", exact, err)
	}

	f.exec(t, "DELETE FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA'", requestID)
	result, err = worker.PurgePrimary(f.context, *again)
	if result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("missing root alone was accepted as proof: %v, %v", result, err)
	}
}

func TestBookWorkerPrimaryDataRollback(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want error
	}{
		{"captured artifact changed", `UPDATE trading_source_artifacts SET object_key='unexpected' WHERE id=201`, bookdelete.ErrIntegrity},
		{"missing prerequisite", `DELETE FROM trading_deletion_checkpoints WHERE component='COMPUTE_RUNTIME'`, bookdelete.ErrIntegrity},
		{"write failure", `ALTER TABLE trading_deletion_checkpoints ADD CHECK (component<>'PRIMARY_DATA')`, bookdelete.ErrUnavailable},
		{"root delete suppressed", `
CREATE FUNCTION suppress_book_purge() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END; $$;
CREATE TRIGGER suppress_book_purge BEFORE DELETE ON trading_books FOR EACH ROW EXECUTE FUNCTION suppress_book_purge()`, bookdelete.ErrIntegrity},
		{"lease expires before checkpoint", `
CREATE FUNCTION expire_primary_lease() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp() WHERE target_id=OLD.id;
    RETURN OLD;
END;
$$;
CREATE TRIGGER expire_primary_lease AFTER DELETE ON trading_books FOR EACH ROW EXECUTE FUNCTION expire_primary_lease()`, bookdelete.ErrLeaseLost},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, worker, lease := setupPrimaryData(t)
			f.exec(t, tc.sql)

			result, err := worker.PurgePrimary(f.context, lease)
			if !errors.Is(err, tc.want) || result != bookdelete.PrimaryPurgeUnconfirmed {
				t.Fatalf("failed purge returned progress: %v, %v", result, err)
			}
			if _, err := worker.LoadCheckpoints(f.context, lease); err != nil {
				t.Fatalf("rollback lost original lease: %v", err)
			}
			var retained bool
			err = f.db.Other.QueryRow(f.context, `
SELECT EXISTS (SELECT 1 FROM trading_books b WHERE b.id=r.target_id AND b.latest_ledger_revision_id IS NOT NULL)
    AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND created_ledger_revision_id IS NOT NULL)
    AND EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=201)
    AND EXISTS (SELECT 1 FROM trading_normalization_result_staging WHERE run_id=$2)
    AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=r.id AND component='PRIMARY_DATA')
    AND NOT EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=r.id AND target_type='TRADING_IMPORT_SESSION')
FROM trading_deletion_requests r WHERE id=$1`, requestID, firstRunID).Scan(&retained)
			if err != nil || !retained {
				t.Fatalf("failed purge did not roll back data and evidence: %t, %v", retained, err)
			}
		})
	}
}

func TestBookWorkerPrimaryDataRecoversLostCommitResponse(t *testing.T) {
	f, worker, lease := setupPrimaryData(t)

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

	result, err := bindFixture(t, f.context, interrupted).bookWorker(t).PurgePrimary(f.context, lease)
	if result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
		t.Fatalf("ambiguous commit exposed progress: %v, %v", result, err)
	}
	if fault == nil || !fault.Triggered() || fault.Tag() != "COMMIT" {
		t.Fatal("requested COMMIT fault was not exercised")
	}

	next, err := worker.Claim(f.context, testLease)
	if err != nil || next == nil || next.Version != lease.Version+1 {
		t.Fatalf("could not claim the committed purge: %v", err)
	}
	result, err = worker.PurgePrimary(f.context, *next)
	if result != bookdelete.PrimaryPurgeAlreadyRecorded || err != nil {
		t.Fatalf("purge outcome did not recover: %v, %v", result, err)
	}
}

func setupPrimaryData(t *testing.T) (fixture, *deletion.BookWorker, bookdelete.Lease) {
	t.Helper()

	f := temporaryCopiesFixture(t)
	f.exec(t, primaryDataFixture)
	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	if result, err := worker.VerifyComputeRuntime(f.context, lease); result != bookdelete.ComputeRuntimeRecorded || err != nil {
		t.Fatalf("confirm runtime: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	if result, err := worker.VerifyTemporaryCopies(f.context, lease); result != bookdelete.TemporaryCopiesRecorded || err != nil {
		t.Fatalf("confirm copies: %v, %v", result, err)
	}
	lease = reclaimCancellation(t, f, worker)
	started, err := worker.BeginPrimaryPurge(f.context, lease)
	assertPrimaryPurgeLease(t, started, err, lease)

	return f, worker, *started
}
