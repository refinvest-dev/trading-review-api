package bookdeletion_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const sessionRemediationID = admittedSessionID - 1

// delegatedSession admits the deletion of Session 101 in a Book that also has a
// Session of its own, so the parent counts both and works on one.
func delegatedSession(t *testing.T) fixture {
	t.Helper()

	f := setupSessionAdmission(t)
	f.withKeyColumns(t)
	f.exec(t, `
INSERT INTO trading_import_sessions (id,trading_book_id,owner_member_id,deletion_generation)
VALUES (103,9223372036854775807,9007199254740993,0);
INSERT INTO trading_source_artifacts (id,import_session_id,object_key,artifact_role)
VALUES (205,103,'other-raw','TRADE_HISTORY');
INSERT INTO trading_ledger_revisions (id,trading_book_id,import_session_id)
VALUES ('00000000-0000-0000-0000-000000000503',9223372036854775807,103);
INSERT INTO trading_source_evidence_snapshots VALUES (9223372036854775807,'own',103,205);
INSERT INTO trading_records VALUES (9223372036854775807,'record','own');
INSERT INTO trading_ledger_revision_records
VALUES ('00000000-0000-0000-0000-000000000503',9223372036854775807,'record','own')`)
	if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
		t.Fatal("admit Session deletion:", err)
	}

	return f
}

// removeSession101 applies the Session cleanup order of the execution design.
// These cases only vary the recorded progress; the Session Worker tests run the
// real removal.
func (f fixture) removeSession101(t *testing.T) {
	t.Helper()

	const runs = `(SELECT id FROM trading_normalization_runs WHERE import_session_id=101)`
	const revisions = `(SELECT id FROM trading_ledger_revisions WHERE import_session_id=101)`
	f.exec(t, `
UPDATE trading_books SET latest_ledger_revision_id=NULL WHERE latest_ledger_revision_id IN `+revisions+`;
UPDATE trading_import_sessions SET active_normalization_run_id=NULL,created_ledger_revision_id=NULL WHERE id=101;
DELETE FROM trading_ledger_analytics_supplement WHERE revision_id IN `+revisions+`;
DELETE FROM trading_ledger_allocations WHERE revision_id IN `+revisions+`;
DELETE FROM trading_ledger_revision_records WHERE revision_id IN `+revisions+`;
DELETE FROM trading_ledger_review_units WHERE revision_id IN `+revisions+`;
DELETE FROM trading_ledger_revisions WHERE import_session_id=101;
DELETE FROM trading_records r USING trading_source_evidence_snapshots e
WHERE e.import_session_id=101 AND r.trading_book_id=e.trading_book_id AND r.source_evidence_snapshot_id=e.snapshot_id;
DELETE FROM trading_source_evidence_snapshots WHERE import_session_id=101;
DELETE FROM trading_normalization_ack_dispatches WHERE status<>'PENDING' AND run_id IN `+runs+`;
DELETE FROM trading_normalization_result_staging WHERE run_id IN `+runs+`;
DELETE FROM trading_normalization_audit WHERE run_id IN `+runs+`;
DELETE FROM trading_normalization_dispatches WHERE run_id IN `+runs+`;
DELETE FROM trading_normalization_attempts WHERE run_id IN `+runs+`;
DELETE FROM trading_normalization_runs WHERE import_session_id=101;
DELETE FROM trading_artifact_read_grants WHERE session_id=101;
DELETE FROM trading_source_artifacts WHERE import_session_id=101;
DELETE FROM trading_import_sessions WHERE id=101`)
}

// certify records the Session components and completes the given request.
func (f fixture) certify(t *testing.T, id int64, components int) {
	t.Helper()

	f.exec(t, `
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
SELECT r.id,c.component,r.updated_at FROM trading_deletion_requests r,unnest($2::text[]) AS c(component) WHERE r.id=$1`,
		id, []string{"COMPUTE_RUNTIME", "TEMPORARY_COPIES", "PRIMARY_DATA", "DERIVED_RESULTS",
			"RAW_OBJECTS", "RAW_KEYS"}[:components])
	f.exec(t, `UPDATE trading_deletion_requests SET state='COMPLETED',completed_at=updated_at WHERE id=$1`, id)
}

func (f fixture) failSessionRequest(t *testing.T) {
	t.Helper()

	f.exec(t, `
UPDATE trading_deletion_requests SET state='FAILED',failure_code='DELETION_PARTIALLY_COMPLETED' WHERE id=$1`,
		admittedSessionID)
}

func (f fixture) addSessionRemediation(t *testing.T) {
	t.Helper()

	f.exec(t, `
DROP INDEX trading_deletion_original_scope_uq;
CREATE UNIQUE INDEX trading_deletion_original_scope_uq
    ON trading_deletion_requests(owner_member_id,target_type,target_id) WHERE remediation_of IS NULL`)
	f.exec(t, `
CREATE TEMP TABLE remediation AS SELECT * FROM trading_deletion_requests WHERE id=`+itoa(admittedSessionID)+`;
UPDATE remediation SET id=`+itoa(sessionRemediationID)+`,remediation_of=`+itoa(admittedSessionID)+`,
    state='PURGING_OBJECTS',failure_code=NULL;
INSERT INTO trading_deletion_requests SELECT * FROM remediation;
DROP TABLE remediation`)
}

type sessionProgress struct {
	name string
	// apply moves the Session request after the parent was admitted.
	apply   func(t *testing.T, f fixture)
	settled bool
}

var sessionProgressCases = []sessionProgress{
	{name: "in progress", apply: func(*testing.T, fixture) {}},
	{name: "completed", settled: true, apply: func(t *testing.T, f fixture) {
		f.removeSession101(t)
		f.certify(t, admittedSessionID, 6)
	}},
	{name: "completed but the Session row remains", apply: func(t *testing.T, f fixture) {
		f.certify(t, admittedSessionID, 6)
	}},
	{name: "completed without every component", apply: func(t *testing.T, f fixture) {
		f.removeSession101(t)
		f.certify(t, admittedSessionID, 5)
	}},
	{name: "failed", apply: func(t *testing.T, f fixture) {
		f.failSessionRequest(t)
	}},
	{name: "failed with a running remediation", apply: func(t *testing.T, f fixture) {
		f.failSessionRequest(t)
		f.addSessionRemediation(t)
	}},
	{name: "failed with a completed remediation", settled: true, apply: func(t *testing.T, f fixture) {
		f.failSessionRequest(t)
		f.addSessionRemediation(t)
		f.removeSession101(t)
		f.certify(t, sessionRemediationID, 6)
	}},
}

const nothingPurged = `
SELECT EXISTS (SELECT 1 FROM trading_import_sessions WHERE id=103)
   AND NOT EXISTS (SELECT 1 FROM trading_deletion_checkpoints WHERE request_id=$1)`

func TestBookFollowsItsDelegatedSession(t *testing.T) {
	for _, tc := range sessionProgressCases {
		t.Run(tc.name, func(t *testing.T) {
			f := delegatedSession(t)
			f.admitBookAfterRaw(t)
			tc.apply(t, f)

			if tc.settled {
				f.assertBookStage(t, stageCompleted)
				return
			}
			f.assertBookStage(t, stageRuntime)
			f.assertRawCondition(t, nothingPurged, requestID)
		})
	}
}

func TestAccountFollowsItsDelegatedSession(t *testing.T) {
	for _, tc := range sessionProgressCases {
		t.Run(tc.name, func(t *testing.T) {
			f := delegatedSession(t)
			f.installAccountAdmission(t)
			f.admitAccountForWorker(t)
			tc.apply(t, f)

			if tc.settled {
				if got := driveAdmittedAccount(t, f); got != stageAccountDone {
					t.Fatalf("Account stopped at %q", got)
				}
				return
			}
			if got := driveAdmittedAccount(t, f); got != stageAccountRuntime {
				t.Fatalf("Account went past an unfinished Session: %q", got)
			}
			f.assertRawCondition(t, nothingPurged, accountRequestID)
		})
	}
}

// The delegation is already settled when the parent starts its work.
func TestAccountFollowsASessionDelegatedToItsIndependentBook(t *testing.T) {
	f := delegatedSession(t)
	f.admitBookAfterRaw(t)
	f.removeSession101(t)
	f.certify(t, admittedSessionID, 6)
	f.assertBookStage(t, stageCompleted)

	f.installAccountAdmission(t)
	f.admitAccountForWorker(t)
	worker := f.accountWorker(t)
	plan, err := worker.Plan(f.context, f.claimAccount(t, worker), 0, 1)
	if err != nil || len(plan.Books) != 1 || plan.Books[0].Disposition != accountdelete.BookProofRequired {
		t.Fatalf("plan completed Book dependency: %v", err)
	}
	if _, err := worker.VerifyBookDependency(f.context, plan.Lease, plan.Books[0].BookID); err != nil {
		t.Fatal("verify independent Book:", err)
	}

	lease := certifyAccountPrimaryDataInputs(t, f, worker, plan.Lease)
	lease = purgeAccountForCompletion(t, f, worker, lease)
	lease = enterAccountObjectPurge(t, f, worker, lease)
	if done, err := worker.Complete(f.context, lease); !done || err != nil {
		t.Fatalf("complete Account deletion: %v, %v", done, err)
	}
}

func TestWaitingBookResumesAfterItsDelegatedSession(t *testing.T) {
	f := delegatedSession(t)
	f.admitBookAfterRaw(t)

	worker, lease := claimRuntimePlan(t, f)
	seedTemporaryCopyProofs(t, f)
	result, err := worker.VerifyComputeRuntime(f.context, lease)
	if err != nil || result == bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("Book did not wait for the Session request: %v, %v", result, err)
	}

	f.removeSession101(t)
	f.certify(t, admittedSessionID, 6)
	f.exec(t, `
UPDATE trading_deletion_requests
SET execution_lease_token=NULL,execution_lease_expires_at=NULL,next_attempt_at=clock_timestamp() WHERE id=$1`, requestID)

	result, err = worker.VerifyComputeRuntime(f.context, reclaimCancellation(t, f, worker))
	if err != nil || result != bookdelete.ComputeRuntimeRecorded {
		t.Fatalf("Book did not resume: %v, %v", result, err)
	}
}
