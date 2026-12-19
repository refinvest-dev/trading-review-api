package bookdeletion_test

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
)

func TestSessionAdmissionKeepsTheStatusAndFailureOfEverySessionState(t *testing.T) {
	for _, status := range []string{"RECEIVED", "VALIDATING", "ACCEPTED", "REJECTED", "PROCESSING_FAILED"} {
		t.Run(status, func(t *testing.T) {
			f := setupSessionAdmission(t)
			f.exec(t, `UPDATE trading_import_sessions SET status=$1,failure_code='KEPT_CODE' WHERE id=101`, status)

			if _, err := f.sessionAdmission(t)(f.context, sessionDelete, 7); err != nil {
				t.Fatal(err)
			}
			f.assertRawCondition(t, `
SELECT status=$1 AND failure_code='KEPT_CODE' AND deletion_pending FROM trading_import_sessions WHERE id=101`, status)
		})
	}
}

// Another Session of the Book may share a record ID. It blocks admission only
// when its Revision uses this Session's evidence row.
func TestSessionAdmissionLooksForAnotherRevisionOnItsEvidence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		evidence string
		want     error
	}{
		{name: "same record ID on its own evidence", evidence: "own"},
		{name: "membership on the deleted Session's evidence", evidence: "source", want: sessiondelete.ErrIntegrity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			f.exec(t, `
INSERT INTO trading_import_sessions (id,trading_book_id,owner_member_id,deletion_generation)
VALUES (103,9223372036854775807,9007199254740993,0);
INSERT INTO trading_source_artifacts (id,import_session_id,object_key,artifact_role)
VALUES (205,103,'other-raw','TRADE_HISTORY');
INSERT INTO trading_ledger_revisions (id,trading_book_id,import_session_id)
VALUES ('00000000-0000-0000-0000-000000000503',9223372036854775807,103);
INSERT INTO trading_source_evidence_snapshots VALUES (9223372036854775807,'own',103,205);
INSERT INTO trading_records VALUES (9223372036854775807,'record','own')`)
			f.exec(t, `
INSERT INTO trading_ledger_revision_records
VALUES ('00000000-0000-0000-0000-000000000503',9223372036854775807,'record',$1)`, tc.evidence)

			receipt, err := f.sessionAdmission(t)(f.context, sessionDelete, 7)
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected admission: %+v, %v", receipt, err)
			}
			if tc.want != nil {
				f.assertNoSessionAdmission(t)
				return
			}
			if receipt.Affected.LedgerRevisions != 1 {
				t.Fatalf("another Session's Revision entered the scope: %+v", receipt.Affected)
			}
		})
	}
}

// Identities carry no Revision link, so only a Book without any is an exact zero.
func TestSessionAdmissionRefusesAnUncountableReprocessingInventory(t *testing.T) {
	for _, tc := range []struct{ name, arrange string }{
		{name: "identity on the Book", arrange: `INSERT INTO trading_reprocessing_run_identities
VALUES (1,9007199254740993,9223372036854775807)`},
		{name: "Analysis identity on the Book", arrange: `INSERT INTO trading_analysis_run_identities
VALUES (1,9007199254740993,9223372036854775807)`},
		{name: "identity table missing", arrange: `ALTER TABLE trading_reprocessing_run_identities RENAME TO moved_identities`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupSessionAdmission(t)
			f.exec(t, tc.arrange)

			receipt, err := f.sessionAdmission(t)(f.context, sessionDelete, 7)
			if !errors.Is(err, sessiondelete.ErrUnavailable) || receipt.ID != 0 {
				t.Fatalf("unknown Run count was admitted: %+v, %v", receipt, err)
			}
			f.assertNoSessionAdmission(t)
		})
	}
}

func TestSessionAdmissionFollowsAnEarlierRawArtifactRequest(t *testing.T) {
	f := setupSessionAdmission(t)
	f.admitRawForExecution(t)

	receipt, err := f.sessionAdmission(t)(f.context, sessionDelete, 7)
	if err != nil || receipt.Affected.Artifacts != 2 || receipt.Generation != 6 {
		t.Fatalf("Session admission after Raw-only: %+v, %v", receipt, err)
	}
	f.assertRawCondition(t, `
SELECT (SELECT count(*)=2 FROM trading_deletion_requests WHERE id IN ($1,$2) AND state='REQUESTED')
   AND (SELECT count(*)=2 FROM trading_deletion_object_tasks WHERE request_id=$2)`, rawRequestID, admittedSessionID)
}
