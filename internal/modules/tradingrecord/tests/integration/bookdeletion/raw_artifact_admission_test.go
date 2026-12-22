package bookdeletion_test

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/raw-artifact-admission.sql
var rawAdmissionFixture string

const rawRequestID int64 = requestID - 11

var rawDelete = artifactdelete.Command{OwnerID: 9007199254740993, ArtifactID: 201, Key: "raw-delete"}

func setupRawAdmission(t *testing.T) fixture {
	t.Helper()
	f := setupWrite(t)
	for _, name := range []string{"0001_raw_upload_candidates.sql", "0008_raw_artifact_deletion_details.sql", "0009_raw_deletion_normalization_inventory.sql"} {
		raw, err := os.ReadFile("../../../../../../migrations/tradingrecord/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, string(raw))
	}
	f.exec(t, rawAdmissionFixture)

	return f
}

func (f fixture) rawAdmission(t *testing.T) artifactdelete.Execute {
	t.Helper()

	execute, err := recorddeletion.NewRawArtifact(f.db.Pool, f.runner, f.lockRawMember)
	if err != nil {
		t.Fatal(err)
	}
	return execute
}

func (f fixture) lockRawMember(ctx context.Context, scope *database.Scope, owner, revision int64) error {
	var allowed bool
	var current int64
	err := scope.Scan(ctx, f.db.Pool, `
SELECT allowed,revision FROM auth_member_access WHERE member_id=$1 FOR SHARE`, []any{owner}, &allowed, &current)
	if err != nil {
		return err
	}
	if !allowed {
		return artifactdelete.ErrAuthorityDenied
	}
	if current != revision {
		return artifactdelete.ErrAuthorityUnavailable
	}

	return nil
}

func TestRawArtifactAdmissionFreezesOnlyItsSourceAndExecution(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `
INSERT INTO trading_raw_upload_candidates(storage_id,object_key,artifact_id,owner_member_id,trading_book_id,import_session_id,session_generation,expires_at)
VALUES ('00000000-0000-0000-0000-000000000241','pending-copy',201,9007199254740993,9223372036854775807,101,4,now())`)
	admit := f.rawAdmission(t)

	receipt, err := admit(f.context, rawDelete, 7, rawRequestID)
	if err != nil || receipt.ID != rawRequestID || receipt.State != "REQUESTED" ||
		receipt.ArtifactID != 201 || receipt.Generation != 5 ||
		receipt.Affected != (artifactdelete.AffectedResources{Artifacts: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"}) ||
		!receipt.RevokedAt.Equal(receipt.RequestedAt) {
		t.Fatalf("unexpected Raw-only receipt: %+v, %v", receipt, err)
	}
	f.assertRawAdmitted(t, rawRequestID)
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_raw_artifact_deletion_details
    WHERE request_id=$1 AND artifact_version=0 AND candidate_object_key='pending-copy'
      AND candidate_storage_id='00000000-0000-0000-0000-000000000241')`, rawRequestID)

	otherKey := rawDelete
	otherKey.Key = "other-raw-key"
	same, err := admit(f.context, otherKey, 7, 0)
	if err != nil || !reflect.DeepEqual(receipt, same) {
		t.Fatalf("new key did not bind the original receipt: %+v, %v", same, err)
	}
	otherKey.ArtifactID = 202
	if _, err := admit(f.context, otherKey, 7, 0); !errors.Is(err, artifactdelete.ErrConflict) {
		t.Fatalf("expected conflict before looking up a foreign target: %v", err)
	}
	f.assertRawCondition(t, `
SELECT count(*)=2 AND bool_and(resource_id=$1) FROM trading_idempotency WHERE operation_id='deleteTradingSourceArtifact'`, rawRequestID)
}

func (f fixture) assertRawAdmitted(t *testing.T, id int64) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND deletion_generation=5 AND version=1 AND NOT deletion_pending
               AND status='PROCESSING_FAILED' AND failure_code='SOURCE_ARTIFACT_DELETED' AND NOT failure_retryable)
   AND (SELECT bool_and(deletion_generation=0 AND status='ACTIVE') FROM trading_accounts)
   AND (SELECT bool_and(deletion_generation=0 AND status='ACTIVE') FROM trading_books)
   AND EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=201 AND version=1 AND retention_status='DELETION_PENDING')
   AND EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=203 AND version=0 AND retention_status='ACTIVE')
   AND EXISTS (SELECT 1 FROM trading_deleted_resources WHERE deletion_request_id=$1 AND target_type='TRADING_SOURCE_ARTIFACT' AND target_id=201)
   AND EXISTS (SELECT 1 FROM trading_deletion_worksets WHERE request_id=$1)
   AND EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1 AND artifact_id=201 AND object_key='fixture-raw')
   AND EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1 AND session_id=101 AND account_id=9223372036854775806)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_revision_tasks WHERE request_id=$1)
   AND (SELECT count(*)=2 FROM trading_ledger_revisions)
   AND (SELECT count(*)=2 AND bool_and(deletion_generation=2 AND current_deletion_generation=5)
        FROM trading_deletion_runtime_tasks WHERE request_id=$1)
   AND (SELECT array_agg(scope_type ORDER BY scope_type)=ARRAY['ARTIFACT','RAW_SLOT','RUN']
        FROM trading_deletion_copy_tasks WHERE request_id=$1)
   AND (SELECT count(*)=1 FROM trading_deletion_dispatch_tasks WHERE request_id=$1)
   AND EXISTS (SELECT 1 FROM trading_normalization_runs WHERE id='00000000-0000-0000-0000-000000000301' AND status='OBSOLETE')
   AND EXISTS (SELECT 1 FROM trading_normalization_runs WHERE id='00000000-0000-0000-0000-000000000303' AND status='PUBLISHED')
   AND EXISTS (SELECT 1 FROM trading_normalization_dispatches WHERE id='00000000-0000-0000-0000-000000000601' AND status='OBSOLETE')
   AND EXISTS (SELECT 1 FROM trading_normalization_dispatches WHERE id='00000000-0000-0000-0000-000000000602' AND status='RESULT_READY')
   AND (SELECT array_agg(token_hash)=ARRAY['other-run-sibling'] FROM trading_artifact_read_grants)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`, id)
}

func (f fixture) assertRawCondition(t *testing.T, query string, args ...any) {
	t.Helper()
	var matches bool
	err := f.db.Other.QueryRow(f.context, query, args...).Scan(&matches)
	if err != nil || !matches {
		t.Fatalf("Raw-only SQL assertion did not hold: %t, %v", matches, err)
	}
}

func TestRawArtifactAdmissionRollsBackAllWrites(t *testing.T) {
	f := setupRawAdmission(t)
	admit := f.rawAdmission(t)
	f.exec(t, `ALTER TABLE trading_deletion_copy_tasks ADD CONSTRAINT reject_run_copy CHECK (scope_type<>'RUN')`)

	receipt, err := admit(f.context, rawDelete, 7, rawRequestID)
	if !errors.Is(err, artifactdelete.ErrIntegrity) || receipt.ID != 0 {
		t.Fatalf("staged write failure should roll back: %+v, %v", receipt, err)
	}
	f.assertRawNotAdmitted(t)

	f.exec(t, `ALTER TABLE trading_deletion_copy_tasks DROP CONSTRAINT reject_run_copy`)
	if _, err := admit(f.context, rawDelete, 7, rawRequestID); err != nil {
		t.Fatal(err)
	}
	f.assertRawAdmitted(t, rawRequestID)
}

func (f fixture) assertRawNotAdmitted(t *testing.T) {
	t.Helper()
	f.assertRawCondition(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deleted_resources)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_requests)
   AND NOT EXISTS (SELECT 1 FROM trading_idempotency)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_worksets)
   AND NOT EXISTS (SELECT 1 FROM trading_raw_artifact_deletion_details)
   AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND status='VALIDATING' AND deletion_generation=4 AND version=0)
   AND EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=201 AND version=0 AND retention_status='ACTIVE')
   AND (SELECT count(*)=3 FROM trading_artifact_read_grants)`)
}

func TestRawArtifactAdmissionConcurrentKeysConverge(t *testing.T) {
	for _, differentKey := range []bool{false, true} {
		name := "same key"
		if differentKey {
			name = "different keys"
		}
		t.Run(name, func(t *testing.T) {
			f := setupRawAdmission(t)
			admit := f.rawAdmission(t)
			type result struct {
				receipt artifactdelete.Receipt
				err     error
			}
			start := make(chan struct{})
			results := make(chan result, 2)
			for i := range 2 {
				cmd := rawDelete
				if i == 1 && differentKey {
					cmd.Key = "second-key"
				}
				go func() {
					<-start
					r, err := admit(f.context, cmd, 7, rawRequestID-int64(i))
					results <- result{receipt: r, err: err}
				}()
			}
			close(start)
			first, second := <-results, <-results
			if first.err != nil || second.err != nil || first.receipt.ID == 0 || first.receipt.ID != second.receipt.ID {
				t.Fatalf("keys did not converge: %+v / %+v", first, second)
			}

			f.assertRawAdmitted(t, first.receipt.ID)
			f.assertRawCondition(t, `SELECT count(*)=1 FROM trading_deletion_requests`)
		})
	}
}

func TestRawArtifactAdmissionAndBookDeletionCommitOrder(t *testing.T) {
	t.Run("Book first", func(t *testing.T) {
		f := setupRawAdmission(t)
		if _, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID); err != nil {
			t.Fatal(err)
		}

		if _, err := f.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID); !errors.Is(err, artifactdelete.ErrDeleted) {
			t.Fatalf("Book tombstone did not block new Raw-only admission: %v", err)
		}
		f.assertRawCondition(t, `SELECT count(*)=1 AND bool_and(target_type='TRADING_BOOK') FROM trading_deletion_requests`)
	})
	t.Run("Raw-only first", func(t *testing.T) {
		f := setupRawAdmission(t)
		admit := f.rawAdmission(t)
		original, err := admit(f.context, rawDelete, 7, rawRequestID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := deletion.AdmitBook(f.context, f.runAdmission(true), freshBookDelete, 7, requestID); err != nil {
			t.Fatal(err)
		}

		other := rawDelete
		other.Key = "raw-after-book"
		replay, err := admit(f.context, other, 7, 0)
		if err != nil || !reflect.DeepEqual(replay, original) {
			t.Fatalf("Book tombstone hid the original Raw-only receipt: %+v, %v", replay, err)
		}
		other.ArtifactID = 203
		other.Key = "other-artifact"
		if _, err := admit(f.context, other, 7, rawRequestID-1); !errors.Is(err, artifactdelete.ErrDeleted) {
			t.Fatalf("Book tombstone did not block the untouched artifact: %v", err)
		}
	})
}

func TestRawArtifactAdmissionPreservesUnresolvedLegacyRunWithoutPurgingIt(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `UPDATE trading_normalization_runs SET input_json='{}' WHERE id='00000000-0000-0000-0000-000000000301'`)
	if _, err := f.rawAdmission(t)(f.context, rawDelete, 7, rawRequestID); err != nil {
		t.Fatal(err)
	}

	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 AND legacy_coverage_unknown)
   AND EXISTS (SELECT 1 FROM trading_raw_artifact_deletion_details WHERE request_id=$1
        AND unresolved_run_ids=ARRAY['00000000-0000-0000-0000-000000000301'::uuid])
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1)
   AND EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND status='PROCESSING_FAILED')
   AND EXISTS (SELECT 1 FROM trading_normalization_runs WHERE id='00000000-0000-0000-0000-000000000301' AND status='OBSOLETE')`, rawRequestID)
}

func TestRawArtifactAdmissionRequiresCurrentMemberAndActiveParents(t *testing.T) {
	f := setupRawAdmission(t)
	admit := f.rawAdmission(t)
	for _, config := range []struct {
		update   string
		revision int64
		want     error
	}{
		{revision: 6, want: artifactdelete.ErrAuthorityUnavailable},
		{update: "UPDATE auth_member_access SET allowed=false WHERE member_id=9007199254740993", revision: 7, want: artifactdelete.ErrAuthorityDenied},
		{update: "UPDATE auth_member_access SET allowed=true WHERE member_id=9007199254740993; UPDATE trading_books SET status='ARCHIVED' WHERE id=9223372036854775807", revision: 7, want: artifactdelete.ErrDeleted},
	} {
		if config.update != "" {
			f.exec(t, config.update)
		}
		if _, err := admit(f.context, rawDelete, config.revision, rawRequestID); !errors.Is(err, config.want) {
			t.Fatalf("expected %v, got %v", config.want, err)
		}
		f.assertRawNotAdmitted(t)
	}

	foreign := rawDelete
	foreign.ArtifactID = 202
	if _, err := admit(f.context, foreign, 7, rawRequestID); !errors.Is(err, artifactdelete.ErrNotFound) {
		t.Fatalf("foreign target disclosed: %v", err)
	}
}

func TestRawArtifactAdmissionMemberWriteAndAdmissionSerialize(t *testing.T) {
	t.Run("Member block first", func(t *testing.T) {
		f := setupRawAdmission(t)
		admit := f.rawAdmission(t)
		block, err := f.db.Other.Begin(f.context)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = block.Rollback(context.Background()) }()

		var holder int32
		if err := block.QueryRow(f.context, "SELECT pg_backend_pid()").Scan(&holder); err != nil {
			t.Fatal(err)
		}
		if _, err := block.Exec(f.context, `UPDATE auth_member_access SET allowed=false, revision=8 WHERE member_id=$1`, rawDelete.OwnerID); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := admit(f.context, rawDelete, 7, rawRequestID)
			done <- err
		}()

		waitForBlocker(t, f, holder, "")
		if err := block.Commit(f.context); err != nil {
			t.Fatal(err)
		}
		if err := waitControlResult(t, f, done); !errors.Is(err, artifactdelete.ErrAuthorityDenied) {
			t.Fatalf("committed Member block was ignored: %v", err)
		}
		f.assertRawNotAdmitted(t)
	})

	t.Run("admission first", func(t *testing.T) {
		f := setupRawAdmission(t)
		ready := make(chan int32, 1)
		gate, release := context.WithCancel(f.context)
		defer release()
		admit, err := recorddeletion.NewRawArtifact(f.db.Pool, f.runner, func(
			ctx context.Context, scope *database.Scope, owner, revision int64,
		) error {
			if err := f.lockRawMember(ctx, scope, owner, revision); err != nil {
				return err
			}
			var pid int32
			if err := scope.Scan(ctx, f.db.Pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
				return err
			}
			ready <- pid
			<-gate.Done()
			return ctx.Err()
		})
		if err != nil {
			t.Fatal(err)
		}

		admitted := make(chan error, 1)
		go func() {
			_, err := admit(f.context, rawDelete, 7, rawRequestID)
			admitted <- err
		}()
		var holder int32
		select {
		case holder = <-ready:
		case err := <-admitted:
			t.Fatalf("admission ended before holding the Member lock: %v", err)
		case <-f.context.Done():
			t.Fatal("admission did not hold the Member lock")
		}

		blocked := make(chan error, 1)
		go func() {
			_, err := f.db.Other.Exec(f.context, `UPDATE auth_member_access SET allowed=false,revision=8 WHERE member_id=$1`, rawDelete.OwnerID)
			blocked <- err
		}()
		waitForBlocker(t, f, holder, "")
		release()

		if err := waitControlResult(t, f, admitted); err != nil {
			t.Fatal(err)
		}
		if err := waitControlResult(t, f, blocked); err != nil {
			t.Fatal(err)
		}
		f.assertRawAdmitted(t, rawRequestID)
		if _, err := f.rawAdmission(t)(f.context, rawDelete, 7, 0); !errors.Is(err, artifactdelete.ErrAuthorityDenied) {
			t.Fatalf("blocked Member could replay the existing receipt: %v", err)
		}
	})
}

func TestRawArtifactAdmissionReplaysLegacyAfterArtifactPurge(t *testing.T) {
	f := setupRawAdmission(t)
	f.exec(t, `
INSERT INTO trading_deletion_requests(id,owner_member_id,target_type,target_id,requested_scope,deletion_generation,state,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,analysis_run_count,reprocessing_run_count,
    requested_at,revoked_at,updated_at,backup_purge_due_at,failure_code)
VALUES($1,$2,'TRADING_SOURCE_ARTIFACT',204,'RAW_ONLY',3,'FAILED',0,0,0,0,0,0,0,now(),now(),now(),now()+interval '30 days','DELETION_PARTIALLY_COMPLETED')`,
		rawRequestID, rawDelete.OwnerID)
	cmd := rawDelete
	cmd.ArtifactID = 204
	cmd.Key = "legacy-alias"
	admit := f.rawAdmission(t)
	receipt, err := admit(f.context, cmd, 7, 0)
	if err != nil || receipt.ID != rawRequestID || receipt.State != "FAILED" ||
		receipt.Affected != (artifactdelete.AffectedResources{SnapshotStatus: "LEGACY_PARTIAL"}) {
		t.Fatalf("legacy receipt was not preserved: %+v, %v", receipt, err)
	}

	f.exec(t, `UPDATE trading_idempotency SET resource_id=$1 WHERE request_key=$2`, rawRequestID+1, cmd.Key)
	if _, err := admit(f.context, cmd, 7, 0); !errors.Is(err, artifactdelete.ErrIntegrity) {
		t.Fatalf("a dangling key binding was treated as a fresh request: %v", err)
	}
	f.assertRawCondition(t, `SELECT count(*)=1 FROM trading_deletion_requests`)
}

func TestRawArtifactAdmissionFreezesSeparateGenerationsForTheSameRun(t *testing.T) {
	f := setupRawAdmission(t)
	admit := f.rawAdmission(t)
	if _, err := admit(f.context, rawDelete, 7, rawRequestID); err != nil {
		t.Fatal(err)
	}
	sibling := rawDelete
	sibling.ArtifactID = 203
	sibling.Key = "delete-sibling"
	r, err := admit(f.context, sibling, 7, rawRequestID-1)
	if err != nil || r.Generation != 6 {
		t.Fatalf("second Raw-only request did not receive a fresh generation: %+v, %v", r, err)
	}

	f.assertRawCondition(t, `
SELECT (SELECT deletion_generation=6 AND NOT deletion_pending FROM trading_import_sessions WHERE id=101)
   AND (SELECT count(*)=2 AND bool_and(deletion_generation=2 AND current_deletion_generation=5)
        FROM trading_deletion_runtime_tasks WHERE request_id=$1)
   AND (SELECT count(*)=2 AND bool_and(deletion_generation=2 AND current_deletion_generation=6)
        FROM trading_deletion_runtime_tasks
        WHERE request_id=$2 AND run_id='00000000-0000-0000-0000-000000000301')`, rawRequestID, rawRequestID-1)
}
