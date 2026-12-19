package bookdeletion_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// SHA-256 of the Core fingerprint framing for the Session ID 999.
const legacySessionFingerprint = "233b732f81e02a80b2e056feb991c002595c535b9772a2e239225ed75da55fd7"

func (f fixture) assertNoSessionAdmission(t *testing.T) {
	t.Helper()

	f.assertRawCondition(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE target_type='TRADING_IMPORT_SESSION')
   AND NOT EXISTS (SELECT 1 FROM trading_idempotency WHERE operation_id='deleteTradingImportSession')
   AND NOT EXISTS (SELECT 1 FROM trading_deleted_resources WHERE target_type='TRADING_IMPORT_SESSION')
   AND NOT EXISTS (SELECT 1 FROM trading_reprocessing_session_deletion_worksets)
   AND NOT EXISTS (SELECT 1 FROM trading_analysis_session_deletion_worksets)`)
}

func TestSessionAdmissionStoresNothingWhenItRefuses(t *testing.T) {
	for _, tc := range []struct {
		name     string
		arrange  string
		command  func(sessiondelete.Command) sessiondelete.Command
		revision int64
		want     error
	}{
		{name: "another owner", want: sessiondelete.ErrAuthorityDenied,
			command: func(c sessiondelete.Command) sessiondelete.Command { c.OwnerID = 1; return c }},
		{name: "unknown Session", want: sessiondelete.ErrNotFound,
			command: func(c sessiondelete.Command) sessiondelete.Command { c.SessionID = 999; return c }},
		{name: "invalid key", want: sessiondelete.ErrInvalidKey,
			command: func(c sessiondelete.Command) sessiondelete.Command { c.Key = ""; return c }},
		{name: "stale Member revision", revision: 8, want: sessiondelete.ErrAuthorityDenied},
		{name: "Book blocked", want: sessiondelete.ErrDeleted,
			arrange: `UPDATE trading_books SET status='DELETION_PENDING' WHERE id=9223372036854775807`},
		{name: "Account blocked", want: sessiondelete.ErrDeleted,
			arrange: `UPDATE trading_accounts SET status='DELETION_PENDING' WHERE id=9223372036854775806`},
		{name: "Session already blocked without a request", want: sessiondelete.ErrDeleted,
			arrange: `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=101`},
		{name: "Run generation ahead of the Session", want: sessiondelete.ErrIntegrity,
			arrange: `UPDATE trading_normalization_runs SET deletion_generation=99 WHERE import_session_id=101`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			if tc.arrange != "" {
				f.exec(t, tc.arrange)
			}
			cmd := sessionDelete
			if tc.command != nil {
				cmd = tc.command(cmd)
			}
			revision := int64(7)
			if tc.revision != 0 {
				revision = tc.revision
			}

			receipt, err := f.sessionAdmission(t)(f.context, cmd, revision)
			if !errors.Is(err, tc.want) || receipt.ID != 0 {
				t.Fatalf("unexpected refusal: %+v, %v", receipt, err)
			}
			f.assertNoSessionAdmission(t)
		})
	}
}

func TestSessionAdmissionRollsBackIfAnalysisCannotPersist(t *testing.T) {
	f := setupSessionAdmission(t)
	f.exec(t, `ALTER TABLE trading_analysis_session_deletion_worksets ADD CHECK (false)`)

	receipt, err := f.sessionAdmission(t)(f.context, sessionDelete, 7)
	if receipt.ID != 0 || !errors.Is(err, sessiondelete.ErrUnavailable) {
		t.Fatalf("failed module returned a Session receipt: %+v, %v", receipt, err)
	}
	f.assertNoSessionAdmission(t)
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND NOT deletion_pending AND deletion_generation=4 AND version=0)
   AND NOT EXISTS (SELECT 1 FROM trading_source_artifacts WHERE retention_status='DELETION_PENDING')
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks)`)
}

func TestSessionAdmissionReplaysALegacyReceiptWithoutTheSessionRow(t *testing.T) {
	f := setupSessionAdmission(t)
	f.exec(t, `
INSERT INTO trading_deletion_requests (
    id,owner_member_id,target_type,target_id,requested_scope,state,deletion_generation,
    account_count,book_count,import_session_count,artifact_count,ledger_revision_count,
    analysis_run_count,reprocessing_run_count,count_snapshot_status,requested_at,revoked_at,updated_at,backup_purge_due_at)
VALUES (88,9007199254740993,'TRADING_IMPORT_SESSION',999,'IMPORT_SUBTREE','PURGING_OBJECTS',3,
    0,0,1,2,1,0,0,'LEGACY_PARTIAL',now(),now(),now(),now()+interval '30 days')`)
	f.exec(t, `INSERT INTO trading_idempotency VALUES (9007199254740993,'deleteTradingImportSession','legacy-session',$1,88)`,
		legacySessionFingerprint)

	cmd := sessiondelete.Command{OwnerID: 9007199254740993, SessionID: 999, Key: "legacy-session"}
	receipt, err := f.sessionAdmission(t)(f.context, cmd, 7)
	if err != nil || receipt.ID != 88 || receipt.Generation != 3 || receipt.State != "PURGING_OBJECTS" ||
		receipt.Affected.SnapshotStatus != "LEGACY_PARTIAL" {
		t.Fatalf("legacy receipt was not replayed: %+v, %v", receipt, err)
	}
}

// Both callers must end with the one original request, whether the second one
// waits for the key or for the Account control.
func TestSessionAdmissionConcurrentCallersShareOneRequest(t *testing.T) {
	for _, tc := range []struct{ name, key string }{
		{name: "same key", key: sessionDelete.Key},
		{name: "different key", key: "second-session-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			f.exec(t, `
CREATE FUNCTION pause_session_workset() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(TG_TABLE_SCHEMA),57);
    RETURN NEW;
END;
$$;
CREATE CONSTRAINT TRIGGER pause_session_workset AFTER INSERT ON trading_analysis_session_deletion_worksets
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION pause_session_workset();`)

			barrier, err := f.db.Other.Begin(f.context)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_ = barrier.Rollback(ctx)
			})
			var barrierPID int32
			err = barrier.QueryRow(f.context, `
SELECT pg_backend_pid() FROM pg_advisory_xact_lock(hashtext(current_schema()),57)`).Scan(&barrierPID)
			if err != nil {
				t.Fatal(err)
			}

			admit := f.sessionAdmission(t)
			type result struct {
				receipt sessiondelete.Receipt
				err     error
			}
			run := func(cmd sessiondelete.Command, done chan<- result) {
				receipt, err := admit(f.context, cmd, 7)
				done <- result{receipt: receipt, err: err}
			}

			leader := make(chan result, 1)
			go run(sessionDelete, leader)
			waitForBlocker(t, f, barrierPID, "advisory")
			var leaderPID int32
			err = f.db.Pool.QueryRow(f.context, `
SELECT pid FROM pg_stat_activity WHERE $1::integer=ANY(pg_blocking_pids(pid)) AND wait_event='advisory'`,
				barrierPID).Scan(&leaderPID)
			if err != nil {
				t.Fatal(err)
			}

			second := sessionDelete
			second.Key = tc.key
			follower := make(chan result, 1)
			go run(second, follower)
			waitForBlocker(t, f, leaderPID, "")
			if err := barrier.Commit(f.context); err != nil {
				t.Fatal(err)
			}

			first, next := <-leader, <-follower
			if first.err != nil || next.err != nil || !reflect.DeepEqual(first.receipt, next.receipt) {
				t.Fatalf("callers did not share one receipt: %+v, %+v", first, next)
			}
			f.assertRawCondition(t, `
SELECT (SELECT count(*)=1 FROM trading_deletion_requests WHERE target_type='TRADING_IMPORT_SESSION')
   AND (SELECT bool_and(resource_id=$1) FROM trading_idempotency WHERE operation_id='deleteTradingImportSession')`,
				admittedSessionID)
		})
	}
}

func TestSessionAdmissionSettlesALostCommitResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode int32
		want error
	}{
		{name: "committed response hidden", mode: postgres.CommitResponseHidden},
		{name: "commit not sent", mode: postgres.CommitNotSent, want: sessiondelete.ErrOutcomeUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)

			var wire *postgres.CommitWire
			var fault *postgres.CommitFaultConn
			config := f.db.Pool.Config()
			config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
				// The ID-less pass rolls back, so the first COMMIT is the storing one.
				if data.SQL == "commit" && fault == nil {
					fault = wire.Arm(tc.mode, nil)
				}
			})
			wire = postgres.OpenCommitWire(t, f.context, config)
			db := f.db
			db.Pool = wire.Pool
			interrupted := bindFixture(t, f.context, db)

			receipt, err := interrupted.sessionAdmission(t)(f.context, sessionDelete, 7)
			if fault == nil || !fault.Triggered() {
				t.Fatal("requested COMMIT transport failure was not exercised")
			}
			if tc.want == nil {
				if err != nil || receipt.ID != admittedSessionID {
					t.Fatalf("committed admission was not reconciled: %+v, %v", receipt, err)
				}
				return
			}
			if !errors.Is(err, tc.want) || !errors.Is(err, database.ErrCommitUnknown) || receipt.ID != 0 {
				t.Fatalf("unsent COMMIT did not report an unknown outcome: %+v, %v", receipt, err)
			}
			f.assertNoSessionAdmission(t)
		})
	}
}

// A parent may rely only on a request the Session Worker will claim.
func TestParentKeepsASessionWhoseRequestCannotBeClaimed(t *testing.T) {
	for _, tc := range []struct {
		name      string
		change    string
		delegated bool
	}{
		{name: "failed", delegated: true, change: `UPDATE trading_deletion_requests
SET state='FAILED',failure_code='DELETION_PARTIALLY_COMPLETED' WHERE id=$1`},
		{name: "no workset", change: `DELETE FROM trading_deletion_worksets WHERE request_id=$1`},
		{name: "legacy scope", change: `UPDATE trading_deletion_requests SET requested_scope='IMPORT_SUBTREE' WHERE id=$1`},
		{name: "completed", change: `UPDATE trading_deletion_requests
SET state='COMPLETED',completed_at=updated_at WHERE id=$1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
				t.Fatal("admit Session deletion:", err)
			}
			f.exec(t, tc.change, admittedSessionID)

			f.admitBookAfterRaw(t)
			f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_delegated_sessions WHERE request_id=$1)=$2
   AND EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1 AND session_id=101)<>$2
   AND EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1
               AND (import_session_count,artifact_count,ledger_revision_count)=(1,2,1))`, requestID, tc.delegated)
		})
	}
}

func TestAccountAdmissionDelegatesASessionOfItsInternalBook(t *testing.T) {
	f := setupSessionAdmission(t)
	f.installAccountAdmission(t)
	if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
		t.Fatal("admit Session deletion:", err)
	}

	receipt, err := f.accountAdmission(t)(f.context, freshAccountDelete, 7, accountRequestID)
	want := accountdelete.AffectedResources{
		Accounts: 1, Books: 1, ImportSessions: 1, Artifacts: 2, LedgerRevisions: 1,
		SnapshotStatus: "REQUEST_TIME_SNAPSHOT",
	}
	if err != nil || receipt.Affected != want {
		t.Fatalf("Account snapshot lost the delegated Session: %+v, %v", receipt, err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_deletion_delegated_sessions WHERE request_id=$1 AND session_id=101
               AND session_request_id=$2 AND artifact_count=2 AND ledger_revision_count=1)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_session_tasks WHERE request_id=$1)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_object_tasks WHERE request_id=$1)`, accountRequestID, admittedSessionID)
}
