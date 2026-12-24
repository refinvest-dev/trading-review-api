package bookdeletion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

const otherRevisionID = "00000000-0000-0000-0000-000000000503"

// sessionWorkerSetup has Session 101, which the tests delete, and Session 103 in
// the same Book. Both use the record ID 'record' over their own evidence, and
// the Book's latest Revision is the one of Session 101.
func sessionWorkerSetup(t *testing.T) fixture {
	t.Helper()

	f := setupSessionAdmission(t)
	f.addOtherSession(t)

	return f
}

func (f fixture) addOtherSession(t *testing.T) {
	t.Helper()

	f.withKeyColumns(t)
	f.exec(t, `
ALTER TABLE trading_ledger_revisions ADD COLUMN revision_number integer NOT NULL DEFAULT 1;
UPDATE trading_ledger_revisions SET revision_number=4 WHERE import_session_id=101;
INSERT INTO trading_import_sessions (id,trading_book_id,owner_member_id,deletion_generation)
VALUES (103,9223372036854775807,9007199254740993,0);
INSERT INTO trading_source_artifacts (id,import_session_id,object_key,artifact_role)
VALUES (205,103,'other-raw','TRADE_HISTORY');
INSERT INTO trading_ledger_revisions (id,trading_book_id,import_session_id,revision_number)
VALUES ('`+otherRevisionID+`',9223372036854775807,103,1);
INSERT INTO trading_source_evidence_snapshots VALUES (9223372036854775807,'own',103,205);
INSERT INTO trading_records VALUES (9223372036854775807,'record','own');
INSERT INTO trading_ledger_revision_records VALUES ('`+otherRevisionID+`',9223372036854775807,'record','own');
INSERT INTO trading_ledger_review_units VALUES ('`+otherRevisionID+`','unit');
INSERT INTO trading_ledger_allocations VALUES ('`+otherRevisionID+`','record','unit');
INSERT INTO trading_ledger_analytics_supplement VALUES ('`+otherRevisionID+`','unit')`)
}

func (f fixture) admitSession(t *testing.T) {
	t.Helper()

	if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
		t.Fatal("admit Session deletion:", err)
	}
}

// absentEffects reports every external copy as absent. The Worker Main test
// runs the real storage and Compute effects.
func absentEffects() deletion.CleanupEffects {
	return deletion.CleanupEffects{
		Normalization: func(context.Context, bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
			return bookdelete.NormalizationResult{VerifiedAbsentAt: time.Now()}, nil
		},
		AnalysisRuntime: func(context.Context, bookdelete.AnalysisRuntimeDeletion) (bookdelete.AnalysisRuntimeResult, error) {
			return bookdelete.AnalysisRuntimeResult{VerifiedAbsentAt: time.Now()}, nil
		},
		RunCopy:     func(context.Context, string) (bookdelete.CopyResult, error) { return bookdelete.CopyAbsent, nil },
		SessionCopy: func(context.Context, int64) (bookdelete.CopyResult, error) { return bookdelete.CopyAbsent, nil },
		ArtifactCopy: func(context.Context, bookdelete.ArtifactCopyTarget) (bookdelete.CopyResult, error) {
			return bookdelete.CopyAbsent, nil
		},
		LegacyCopy: func(context.Context, bookdelete.LegacyCopyTarget) (bookdelete.CopyResult, error) {
			return bookdelete.CopyAbsent, nil
		},
		RawObject: absentRawObject,
	}
}

func (f fixture) sessionWorker(t *testing.T) *deletion.BookWorker {
	t.Helper()

	worker, err := bootstrap.NewSessionDeletionWorker(f.db.Pool, f.runner)
	if err != nil {
		t.Fatal(err)
	}

	return worker
}

type sessionStop struct {
	state       string
	checkpoints int
}

var sessionCompleted = sessionStop{state: "COMPLETED", checkpoints: 6}

// driveSession ticks the real cycle. A step that has to wait keeps its lease, so
// later ticks find nothing to claim and the request stays where it stopped.
func driveSession(t *testing.T, f fixture) sessionStop {
	t.Helper()

	cycle := deletion.NewBookCycle(f.sessionWorker(t), absentEffects())
	for range 30 {
		if err := cycle.Tick(f.context, testLease); err != nil {
			t.Fatal("tick:", err)
		}
	}

	return f.sessionStop(t)
}

func (f fixture) sessionStop(t *testing.T) sessionStop {
	t.Helper()

	var stop sessionStop
	err := f.db.Other.QueryRow(f.context, `
SELECT state,(SELECT count(*) FROM trading_deletion_checkpoints c WHERE c.request_id=r.id)
FROM trading_deletion_requests r WHERE id=$1`, admittedSessionID).Scan(&stop.state, &stop.checkpoints)
	if err != nil {
		t.Fatal(err)
	}

	return stop
}

const session101Removed = `
SELECT NOT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_source_artifacts WHERE import_session_id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE import_session_id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_source_evidence_snapshots WHERE import_session_id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_records WHERE source_evidence_snapshot_id='source'
                   AND trading_book_id=9223372036854775807)
   AND NOT EXISTS (SELECT 1 FROM trading_normalization_runs WHERE import_session_id=101)
   AND (SELECT count(*)>0 AND bool_and(status='PENDING') FROM trading_normalization_ack_dispatches
        WHERE run_id='00000000-0000-0000-0000-000000000301')`

const session103Kept = `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=103)
   AND EXISTS (SELECT 1 FROM trading_source_artifacts WHERE id=205 AND object_key='other-raw')
   AND EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE id='` + otherRevisionID + `')
   AND EXISTS (SELECT 1 FROM trading_records WHERE trading_book_id=9223372036854775807
               AND record_id='record' AND source_evidence_snapshot_id='own')
   AND (SELECT count(*)=1 FROM trading_ledger_revision_records WHERE revision_id='` + otherRevisionID + `')
   AND (SELECT count(*)=1 FROM trading_ledger_allocations WHERE revision_id='` + otherRevisionID + `')
   AND (SELECT count(*)=1 FROM trading_ledger_analytics_supplement WHERE revision_id='` + otherRevisionID + `')
   AND EXISTS (SELECT 1 FROM trading_books WHERE id=9223372036854775807 AND status='ACTIVE')`

func TestSessionWorkerRemovesItsSessionAndKeepsTheBook(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.admitSession(t)

	if got := driveSession(t, f); got != sessionCompleted {
		t.Fatalf("Session stopped at %+v", got)
	}
	f.assertRawCondition(t, session101Removed)
	f.assertRawCondition(t, session103Kept)
	f.assertRawCondition(t, `
SELECT completed_at IS NOT NULL AND execution_lease_token IS NULL AND failure_code IS NULL
   AND EXISTS (SELECT 1 FROM trading_deleted_resources t WHERE t.deletion_request_id=r.id)
FROM trading_deletion_requests r WHERE id=$1`, admittedSessionID)
}

func TestSessionWorkerRepointsTheLatestRevision(t *testing.T) {
	cases := []struct {
		name string
		// arrange runs after admission and before the primary removal.
		arrange string
		latest  *string
		moved   bool
	}{
		{name: "to the only other Revision", latest: ptr(otherRevisionID), moved: true},
		{
			name: "to the highest remaining number",
			arrange: `INSERT INTO trading_ledger_revisions (id,trading_book_id,import_session_id,revision_number)
VALUES ('00000000-0000-0000-0000-000000000505',9223372036854775807,103,3)`,
			latest: ptr("00000000-0000-0000-0000-000000000505"), moved: true,
		},
		{
			name: "to null without another Revision",
			arrange: `
DELETE FROM trading_ledger_analytics_supplement WHERE revision_id='` + otherRevisionID + `';
DELETE FROM trading_ledger_allocations WHERE revision_id='` + otherRevisionID + `';
DELETE FROM trading_ledger_review_units WHERE revision_id='` + otherRevisionID + `';
DELETE FROM trading_ledger_revision_records WHERE revision_id='` + otherRevisionID + `';
DELETE FROM trading_ledger_revisions WHERE id='` + otherRevisionID + `'`,
			moved: true,
		},
		{
			name: "not after another Session published",
			arrange: `UPDATE trading_books SET latest_ledger_revision_id='` + otherRevisionID + `'
WHERE id=9223372036854775807`,
			latest: ptr(otherRevisionID),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := sessionWorkerSetup(t)
			f.admitSession(t)
			if tc.arrange != "" {
				f.exec(t, tc.arrange)
			}
			version := f.bookVersion(t)

			if got := driveSession(t, f); got != sessionCompleted {
				t.Fatalf("Session stopped at %+v", got)
			}

			var latest *string
			err := f.db.Other.QueryRow(f.context, `
SELECT latest_ledger_revision_id::text FROM trading_books WHERE id=9223372036854775807`).Scan(&latest)
			if err != nil || (latest == nil) != (tc.latest == nil) || latest != nil && *latest != *tc.latest {
				t.Fatalf("latest Revision: %v, %v", deref(latest), err)
			}
			want := version
			if tc.moved {
				want++
			}
			if got := f.bookVersion(t); got != want {
				t.Fatalf("Book version %d, want %d", got, want)
			}
		})
	}
}

func ptr(v string) *string { return &v }

func deref(v *string) string {
	if v == nil {
		return "null"
	}
	return *v
}

func (f fixture) bookVersion(t *testing.T) int64 {
	t.Helper()

	var version int64
	err := f.db.Other.QueryRow(f.context, `
SELECT version FROM trading_books WHERE id=9223372036854775807`).Scan(&version)
	if err != nil {
		t.Fatal(err)
	}

	return version
}

var sessionWaiting = sessionStop{state: "CANCELLING_JOBS"}

// The Raw-only request of an Artifact comes first. The Session waits until that
// request, or its remediation, is settled.
func TestSessionWorkerWaitsForARawArtifactRequest(t *testing.T) {
	cases := []struct {
		name string
		// apply moves the Raw-only request after the Session was admitted.
		apply func(t *testing.T, f fixture)
		want  sessionStop
	}{
		{name: "in progress", apply: func(*testing.T, fixture) {}, want: sessionWaiting},
		{name: "completed", apply: func(t *testing.T, f fixture) { f.completeRaw(t) }, want: sessionCompleted},
		{name: "failed", apply: func(t *testing.T, f fixture) {
			f.exec(t, failRaw, rawRequestID)
		}, want: sessionWaiting},
		{name: "failed with a running remediation", apply: func(t *testing.T, f fixture) {
			f.exec(t, failRaw, rawRequestID)
			f.remediateRaw(t, "PURGING_OBJECTS", 2)
		}, want: sessionWaiting},
		{name: "failed with a completed remediation", apply: func(t *testing.T, f fixture) {
			f.exec(t, failRaw, rawRequestID)
			f.remediateRaw(t, "COMPLETED", 4)
		}, want: sessionCompleted},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			f.addOtherSession(t)
			f.exec(t, `UPDATE trading_source_artifacts SET object_key=$1 WHERE id=201`, rawOriginalKey)
			f.admitRawForExecution(t)
			f.admitSession(t)
			tc.apply(t, f)

			if got := driveSession(t, f); got != tc.want {
				t.Fatalf("Session stopped at %+v, want %+v", got, tc.want)
			}
		})
	}
}

// An Artifact whose location is unknown cannot be proven absent.
func TestSessionWorkerKeepsAnUnknownLocator(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.exec(t, `UPDATE trading_source_artifacts SET object_key=NULL WHERE id=201`)
	f.admitSession(t)

	got := driveSession(t, f)
	if want := (sessionStop{state: "PURGING_OBJECTS", checkpoints: 4}); got != want {
		t.Fatalf("Session stopped at %+v", got)
	}
}

// A Revision of another Session that depends on this Session's evidence would be
// damaged by the removal, so nothing is removed.
func TestSessionWorkerKeepsEverythingWhenAnotherRevisionDependsOnIt(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.admitSession(t)
	f.exec(t, `
INSERT INTO trading_records VALUES (9223372036854775807,'shared','source');
INSERT INTO trading_ledger_revision_records
VALUES ('`+otherRevisionID+`',9223372036854775807,'shared','source')`)

	cycle := deletion.NewBookCycle(f.sessionWorker(t), absentEffects())
	var err error
	for range 30 {
		if err = cycle.Tick(f.context, testLease); err != nil {
			break
		}
	}
	if !errors.Is(err, bookdelete.ErrIntegrity) {
		t.Fatalf("dependent Revision was not rejected: %v", err)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)
   AND EXISTS (SELECT 1 FROM trading_ledger_revisions WHERE import_session_id=101)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1 AND component='PRIMARY_DATA')`,
		admittedSessionID)
}

// A parent admitted while the Session Worker runs neither stops it nor works on
// the delegated Session.
func TestSessionWorkerFinishesUnderABlockedBookThatThenCompletes(t *testing.T) {
	f := delegatedSession(t)
	f.exec(t, `ALTER TABLE trading_ledger_revisions ADD COLUMN revision_number integer NOT NULL DEFAULT 1`)
	f.admitBookAfterRaw(t)

	if got := driveSession(t, f); got != sessionCompleted {
		t.Fatalf("Session stopped at %+v", got)
	}
	f.assertBookStage(t, stageCompleted)
}

func TestSessionWorkerFinishesUnderABlockedAccountThatThenCompletes(t *testing.T) {
	f := delegatedSession(t)
	f.exec(t, `ALTER TABLE trading_ledger_revisions ADD COLUMN revision_number integer NOT NULL DEFAULT 1`)
	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)

	if got := driveSession(t, f); got != sessionCompleted {
		t.Fatalf("Session stopped at %+v", got)
	}
	if got := driveAdmittedAccount(t, f); got != stageAccountDone {
		t.Fatalf("Account stopped at %q", got)
	}
}

func TestSessionWorkerReclaimsAnExpiredLease(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.admitSession(t)
	worker := f.sessionWorker(t)
	first, err := worker.Claim(f.context, testLease)
	if err != nil || first == nil || first.BookID != 9223372036854775807 || first.Phase != bookdelete.PhaseRequested {
		t.Fatalf("claim Session: %+v, %v", first, err)
	}
	if other, err := worker.Claim(f.context, testLease); err != nil || other != nil {
		t.Fatalf("a leased request was claimed again: %v", err)
	}
	f.expireSessionLease(t)
	second, err := worker.Claim(f.context, testLease)
	if err != nil || second == nil || second.Token == first.Token {
		t.Fatalf("expired lease was not reclaimed: %v", err)
	}
	if _, err := worker.BeginCancellation(f.context, *first); !errors.Is(err, bookdelete.ErrLeaseLost) {
		t.Fatalf("the lost lease stayed usable: %v", err)
	}
	f.expireSessionLease(t)

	if got := driveSession(t, f); got != sessionCompleted {
		t.Fatalf("Session stopped at %+v", got)
	}
}

func (f fixture) expireSessionLease(t *testing.T) {
	t.Helper()

	f.exec(t, `
UPDATE trading_deletion_requests SET execution_lease_expires_at=clock_timestamp()-interval '1 second'
WHERE id=$1 AND execution_lease_token IS NOT NULL`, admittedSessionID)
}

func TestSessionWorkerRecoversAnUnknownPrimaryRemoval(t *testing.T) {
	cases := []struct {
		name string
		mode int32
		// removed tells whether the hidden commit reached the database.
		removed bool
	}{
		{name: "reply hidden after commit", mode: postgres.CommitResponseHidden, removed: true},
		{name: "commit not sent", mode: postgres.CommitNotSent},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := sessionWorkerSetup(t)
			f.admitSession(t)
			worker := f.sessionWorker(t)
			cycle := deletion.NewBookCycle(worker, absentEffects())
			for range 30 {
				if f.sessionStop(t).checkpoints == 2 {
					break
				}
				if err := cycle.Tick(f.context, testLease); err != nil {
					t.Fatal("tick:", err)
				}
			}
			lease, err := worker.Claim(f.context, testLease)
			if err != nil || lease == nil {
				t.Fatalf("claim before the primary removal: %v", err)
			}
			started, err := worker.BeginPrimaryPurge(f.context, *lease)
			if err != nil || started == nil {
				t.Fatalf("enter the primary removal: %v", err)
			}

			var wire *postgres.CommitWire
			var fault *postgres.CommitFaultConn
			config := f.db.Pool.Config()
			config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && fault == nil {
					fault = wire.Arm(tc.mode, nil)
				}
			})
			wire = postgres.OpenCommitWire(t, f.context, config)
			interrupted := f.db
			interrupted.Pool = wire.Pool
			result, err := bindFixture(t, f.context, interrupted).sessionWorker(t).PurgePrimary(f.context, *started)
			if result != bookdelete.PrimaryPurgeUnconfirmed || !errors.Is(err, bookdelete.ErrLeaseOutcomeUnknown) {
				t.Fatalf("ambiguous commit exposed a result: %v, %v", result, err)
			}
			if fault == nil || !fault.Triggered() {
				t.Fatal("requested COMMIT fault was not exercised")
			}
			var removed bool
			err = f.db.Other.QueryRow(f.context, `
SELECT NOT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101)`).Scan(&removed)
			if err != nil || removed != tc.removed {
				t.Fatalf("Session removed: %t, %v", removed, err)
			}
			f.expireSessionLease(t)

			if got := driveSession(t, f); got != sessionCompleted {
				t.Fatalf("Session stopped at %+v", got)
			}
			f.assertRawCondition(t, session103Kept)
		})
	}
}

func TestSessionWorkerFailsAfterTheDeadline(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.admitSession(t)
	f.exec(t, expireRequestSQL, admittedSessionID)

	err := deletion.NewBookCycle(f.sessionWorker(t), absentEffects()).Tick(f.context, testLease)

	var failure *bookdelete.ExecutionFailure
	if !errors.As(err, &failure) || !failure.Decision.Terminal || !errors.Is(err, bookdelete.ErrExecutionDeadline) {
		t.Fatalf("deadline was not recorded: %v", err)
	}
	if got := f.sessionStop(t); got != (sessionStop{state: "FAILED"}) {
		t.Fatalf("Session stopped at %+v", got)
	}
	f.assertRawCondition(t, `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=101 AND deletion_pending)`)
}

// The Book and Session requests share the tables and lease columns. Each Worker
// claims only its own scope.
func TestSessionAndBookWorkersClaimOnlyTheirScope(t *testing.T) {
	f := sessionWorkerSetup(t)
	f.admitSession(t)
	if lease, err := f.bookWorker(t).Claim(f.context, testLease); err != nil || lease != nil {
		t.Fatalf("Book Worker claimed a Session request: %v", err)
	}

	other := setupBookWorker(t)
	if lease, err := other.sessionWorker(t).Claim(other.context, testLease); err != nil || lease != nil {
		t.Fatalf("Session Worker claimed a Book request: %v", err)
	}
}
