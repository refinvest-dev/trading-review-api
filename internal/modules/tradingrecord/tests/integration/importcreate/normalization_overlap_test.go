package importcreate_test

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
)

// overlapDocument reads one payload the Compute serializer wrote; testdata/generate_overlapping_import.py is its source.
func overlapDocument(t *testing.T, name string) object {
	t.Helper()
	raw, err := os.ReadFile("testdata/overlapping-import-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var documents map[string]json.RawMessage
	if err := json.Unmarshal(raw, &documents); err != nil {
		t.Fatal(err)
	}
	decoded, err := domain.DecodeStored(string(documents[name]))
	if err != nil {
		t.Fatal(err)
	}
	return decoded.(object)
}

func (r resultRig) serve(t *testing.T, document object, create sentCreate, jobID string) {
	t.Helper()
	r.results.mu.Lock()
	defer r.results.mu.Unlock()
	r.results.document = rebind(t, document, create, jobID, r.jobs.job(jobID).token)
	r.results.payload = encode(t, r.results.document)
}

// secondSession opens another Session in the same Book and drives its job to RESULT_READY.
func (r resultRig) secondSession(t *testing.T, document object) int64 {
	t.Helper()
	second := request()
	second.Key = "request-2"
	created, err := r.admission(t, nil)(r.ctx, second, 1)
	if err != nil {
		t.Fatal("create second import:", err)
	}
	session, err := strconv.ParseInt(created.ID, 10, 64)
	if err != nil || session == r.session || created.TradingBookID != strconv.FormatInt(r.book, 10) {
		t.Fatalf("second Session %+v %v", created, err)
	}
	// Grants are issued for objects that exist but never redeemed here, so the rows reuse the stored ones.
	r.exec(t, `INSERT INTO trading_source_artifacts(id,import_session_id,artifact_role,filename,content_type,byte_size,
 content_sha256,dialect_candidate,retention_status,raw_expires_at,uploaded_at,object_key,wrapped_dek,key_version)
SELECT id+100,$1,artifact_role,filename,content_type,byte_size,content_sha256,dialect_candidate,'ACTIVE',$2,uploaded_at,
 object_key,wrapped_dek,key_version FROM trading_source_artifacts WHERE import_session_id=$3`,
		session, time.Now().Add(24*time.Hour), r.session)

	command := r.validateRig.command("validate-second")
	command.SessionID = session
	if _, err := r.validate(r.ctx, command); err != nil {
		t.Fatal("validate second import:", err)
	}
	r.mustTick(t, true)
	if sent := len(r.compute.requests()); sent != 2 {
		t.Fatalf("creates %d: %+v", sent, r.outcome(t, session))
	}
	create := r.compute.requests()[1]
	jobID := "job-" + create.key[:8]
	r.jobs.job(jobID).status = "COMPLETED"
	r.next(t)
	r.serve(t, document, create, jobID)
	r.due(t)
	return session
}

type sessionOutcome struct{ session, failure, dispatch string }

func (r resultRig) outcome(t *testing.T, session int64) sessionOutcome {
	t.Helper()
	var o sessionOutcome
	if err := r.pool.QueryRow(r.ctx, `SELECT s.status,COALESCE(s.failure_code,d.last_failure_code,''),d.status
FROM trading_import_sessions s JOIN trading_normalization_runs n ON n.import_session_id=s.id
JOIN trading_normalization_dispatches d ON d.run_id=n.id WHERE s.id=$1`, session).
		Scan(&o.session, &o.failure, &o.dispatch); err != nil {
		t.Fatal(err)
	}
	return o
}

// TR-ACC-IMPORT-018 requires the overlapping Session to be ACCEPTED with its own Revision, and TR-ACC-IMPORT-020 the
// same for a trade whose content changed. Both cases record that publication refuses them today: an unchanged
// record has the same recordId in both Sessions, while its sourceEvidenceSnapshotId is derived from the artifact of
// each Session. Change the expectations with the fix.
func TestPublicationOfASecondSessionInTheSameBook(t *testing.T) {
	for name, tc := range map[string]struct {
		document  string
		want      sessionOutcome
		revisions int
	}{
		"separate trades":    {"separate", sessionOutcome{"ACCEPTED", "", "PUBLISHED"}, 2},
		"overlapping trades": {"overlapping", sessionOutcome{"PROCESSING_FAILED", "RESULT_ITEM_CONFLICT", "TERMINAL_FAILURE"}, 1},
		"changed fees":       {"changedFees", sessionOutcome{"PROCESSING_FAILED", "RESULT_ITEM_CONFLICT", "TERMINAL_FAILURE"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultRig(t)
			r.serve(t, overlapDocument(t, "first"), r.compute.requests()[0], r.current(t).job)
			r.mustReceive(t, true)
			if got := r.outcome(t, r.session); got != (sessionOutcome{"ACCEPTED", "", "PUBLISHED"}) {
				t.Fatalf("first Session %+v", got)
			}

			second := r.secondSession(t, overlapDocument(t, tc.document))
			r.mustReceive(t, true)
			if got := r.outcome(t, second); got != tc.want {
				t.Fatalf("second Session %+v, want %+v", got, tc.want)
			}
			if n := r.count(t, `SELECT count(*) FROM trading_ledger_revisions`); n != tc.revisions {
				t.Fatal("revisions", n)
			}
			if got := r.outcome(t, r.session); got.session != "ACCEPTED" {
				t.Fatalf("the first Session changed: %+v", got)
			}
		})
	}
}

// The overlapping records differ only in the evidence reference, so nothing else explains the refusal.
func TestOverlappingRecordsDifferOnlyInTheirEvidence(t *testing.T) {
	first := map[string]object{}
	for _, record := range items(overlapDocument(t, "first")["canonicalRecords"]) {
		first[record["recordId"].(string)] = record
	}
	shared := 0
	for _, record := range items(overlapDocument(t, "overlapping")["canonicalRecords"]) {
		earlier, ok := first[record["recordId"].(string)]
		if !ok {
			continue
		}
		shared++
		if earlier["sourceEvidenceSnapshotId"] == record["sourceEvidenceSnapshotId"] {
			t.Fatal("the evidence reference is shared")
		}
		delete(earlier, "sourceEvidenceSnapshotId")
		delete(record, "sourceEvidenceSnapshotId")
		if string(encode(t, earlier)) != string(encode(t, record)) {
			t.Fatalf("records differ in more than the evidence: %v %v", earlier, record)
		}
	}
	if shared != 6 {
		t.Fatal("shared records", shared)
	}
}
