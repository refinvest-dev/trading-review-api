package bookdeletion_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const admittedSessionID int64 = requestID - 21

var sessionDelete = sessiondelete.Command{OwnerID: 9007199254740993, SessionID: 101, Key: "session-delete"}

func setupSessionAdmission(t *testing.T) fixture {
	t.Helper()

	f := setupRawUnderBook(t)
	f.withBookPrimaryData(t)
	ddl, err := os.ReadFile("../../../../../../migrations/analysis/0002_session_deletion_inventory.sql")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, string(ddl))

	return f
}

func (f fixture) sessionAdmission(t *testing.T) sessiondelete.ExecuteAuthorized {
	t.Helper()

	execute, err := bootstrap.NewSessionDeletionAdmission(f.db.Pool, f.runner,
		func(ctx context.Context, scope *database.Scope, owner, revision int64) error {
			var allowed bool
			err := scope.Scan(ctx, f.db.Pool, `SELECT allowed AND revision=$2 FROM auth_member_access
WHERE member_id=$1 FOR SHARE`, []any{owner, revision}, &allowed)
			if err != nil || !allowed {
				return sessiondelete.ErrAuthorityDenied
			}
			return nil
		},
		func(context.Context) (int64, error) { return admittedSessionID, nil })
	if err != nil {
		t.Fatal(err)
	}

	return execute
}

func TestSessionAdmissionBlocksTheSessionAndAParentDelegatesIt(t *testing.T) {
	f := setupSessionAdmission(t)
	admit := f.sessionAdmission(t)

	receipt, err := admit(f.context, sessionDelete, 7)
	want := sessiondelete.AffectedResources{
		ImportSessions: 1, Artifacts: 2, LedgerRevisions: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT",
	}
	if err != nil || receipt.ID != admittedSessionID || receipt.Generation != 5 || receipt.Affected != want {
		t.Fatalf("unexpected Session receipt: %+v, %v", receipt, err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND deletion_pending AND deletion_generation=5
               AND version=1 AND status='VALIDATING' AND failure_code IS NULL)
   AND (SELECT bool_and(retention_status='DELETION_PENDING') FROM trading_source_artifacts WHERE import_session_id=101)
   AND (SELECT bool_and(status='OBSOLETE') FROM trading_normalization_dispatches)
   AND NOT EXISTS (SELECT 1 FROM trading_artifact_read_grants WHERE session_id=101)
   AND (SELECT count(*)=3 AND bool_and(current_deletion_generation=5)
        FROM trading_deletion_runtime_tasks WHERE request_id=$1)
   AND (SELECT count(*)=2 FROM trading_deletion_object_tasks WHERE request_id=$1)
   AND (SELECT count(*)=1 FROM trading_reprocessing_session_deletion_worksets WHERE request_id=$1)
   AND (SELECT count(*)=1 FROM trading_analysis_session_deletion_worksets WHERE request_id=$1)`, admittedSessionID)

	sameTarget := sessionDelete
	sameTarget.Key = "other-session-key"
	again, err := admit(f.context, sameTarget, 7)
	if err != nil || !reflect.DeepEqual(receipt, again) {
		t.Fatalf("new key did not bind the original request: %+v, %v", again, err)
	}
	sameTarget.SessionID = 102
	if _, err := admit(f.context, sameTarget, 7); !errors.Is(err, sessiondelete.ErrConflict) {
		t.Fatalf("expected a key conflict before the target lookup: %v", err)
	}

	f.admitBookAfterRaw(t)
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_delegated_sessions WHERE request_id=$1 AND session_id=101
               AND session_request_id=$2 AND session_generation=5 AND artifact_count=2 AND ledger_revision_count=1)
   AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1
               AND (import_session_count,artifact_count,ledger_revision_count)=(1,2,1))
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_runtime_tasks WHERE request_id=$1)`, requestID, admittedSessionID)

	replayed, err := admit(f.context, sessionDelete, 7)
	if err != nil || !reflect.DeepEqual(receipt, replayed) {
		t.Fatalf("parent admission changed the Session receipt: %+v, %v", replayed, err)
	}
}
