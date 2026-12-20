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
	return documentOf(t, "testdata/overlapping-import-v1.json", name)
}

func documentOf(t *testing.T, path, name string) object {
	t.Helper()
	raw, err := os.ReadFile(path)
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
	return r.addSession(t, r.book, 2, document)
}

// addSession opens one more Session in a Book and drives its job to RESULT_READY. The ordinal is 2 or higher and
// keeps the Session's keys and artifact IDs apart from the others'.
func (r resultRig) addSession(t *testing.T, book int64, ordinal int, document object) int64 {
	t.Helper()
	next := request()
	next.BookID = strconv.FormatInt(book, 10)
	next.Key = "request-" + strconv.Itoa(ordinal)
	created, err := r.admission(t, nil)(r.ctx, next, 1)
	if err != nil {
		t.Fatal("create import:", err)
	}
	session, err := strconv.ParseInt(created.ID, 10, 64)
	if err != nil || session == r.session || created.TradingBookID != next.BookID {
		t.Fatalf("Session %+v %v", created, err)
	}
	// Grants are issued for objects that exist but never redeemed here, so the rows reuse the stored ones.
	r.exec(t, `INSERT INTO trading_source_artifacts(id,import_session_id,artifact_role,filename,content_type,byte_size,
 content_sha256,dialect_candidate,retention_status,raw_expires_at,uploaded_at,object_key,wrapped_dek,key_version)
SELECT id+$4,$1,artifact_role,filename,content_type,byte_size,content_sha256,dialect_candidate,'ACTIVE',$2,uploaded_at,
 object_key,wrapped_dek,key_version FROM trading_source_artifacts WHERE import_session_id=$3`,
		session, time.Now().Add(24*time.Hour), r.session, (ordinal-1)*100)

	command := r.validateRig.command("validate-" + strconv.Itoa(ordinal))
	command.SessionID = session
	if _, err := r.validate(r.ctx, command); err != nil {
		t.Fatal("validate import:", err)
	}
	before := len(r.compute.requests())
	r.mustTick(t, true)
	if sent := len(r.compute.requests()); sent != before+1 {
		t.Fatalf("creates %d: %+v", sent, r.outcome(t, session))
	}
	create := r.compute.requests()[before]

	// The copies borrowed the first Session's stored files for their grants. No two Sessions share an object in a real
	// upload, and a deletion counts on that.
	r.exec(t, `UPDATE trading_source_artifacts SET object_key=regexp_replace(object_key,'[^/]+$',gen_random_uuid()::text)
WHERE import_session_id=$1`, session)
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

// mustKeepItsOwnRecords checks that the rows a Revision names belong to its Session and still hash to its ledger.
func (r resultRig) mustKeepItsOwnRecords(t *testing.T, session int64, document object) {
	t.Helper()
	rows, err := r.pool.Query(r.ctx, `SELECT c.record_json::text,e.import_session_id,v.ledger_content_hash
FROM trading_ledger_revisions v JOIN trading_ledger_revision_records m ON m.revision_id=v.id
JOIN trading_records c ON c.trading_book_id=m.trading_book_id AND c.record_id=m.record_id
  AND c.source_evidence_snapshot_id=m.source_evidence_snapshot_id
JOIN trading_source_evidence_snapshots e ON e.trading_book_id=c.trading_book_id
  AND e.snapshot_id=c.source_evidence_snapshot_id
WHERE v.import_session_id=$1`, session)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var records []object
	var announced string
	for rows.Next() {
		var stored string
		var owner int64
		if err := rows.Scan(&stored, &owner, &announced); err != nil {
			t.Fatal(err)
		}
		if owner != session {
			t.Fatalf("the Revision of %d names evidence of %d", session, owner)
		}
		record, err := domain.DecodeStored(stored)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, record.(object))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := len(items(document["canonicalRecords"])); len(records) != want || want == 0 {
		t.Fatalf("records %d, want %d", len(records), want)
	}
	sum := sectionHash(t, domain.CanonicalRecords, "recordId", "recordHash", records)
	if sum != announced || sum != document["ledgerContentHash"] {
		t.Fatal("ledger content hash", sum, announced, document["ledgerContentHash"])
	}
}

// TR-ACC-IMPORT-018 requires the overlapping Session to be ACCEPTED with its own Revision, and TR-ACC-IMPORT-020 the
// same for a trade whose content changed. An unchanged record has the same recordId in both Sessions, while its
// sourceEvidenceSnapshotId is derived from the artifact of each Session, so each Session stores its own row (ADR-101).
func TestPublicationOfASecondSessionInTheSameBook(t *testing.T) {
	accepted := sessionOutcome{"ACCEPTED", "", "PUBLISHED"}
	for name, document := range map[string]string{
		"separate trades": "separate", "overlapping trades": "overlapping", "changed fees": "changedFees",
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultRig(t)
			r.serve(t, overlapDocument(t, "first"), r.compute.requests()[0], r.current(t).job)
			r.mustReceive(t, true)
			if got := r.outcome(t, r.session); got != accepted {
				t.Fatalf("first Session %+v", got)
			}

			second := r.secondSession(t, overlapDocument(t, document))
			r.mustReceive(t, true)
			if got := r.outcome(t, second); got != accepted {
				t.Fatalf("second Session %+v", got)
			}
			if n := r.count(t, `SELECT count(*) FROM trading_ledger_revisions`); n != 2 {
				t.Fatal("revisions", n)
			}
			if got := r.outcome(t, r.session); got.session != "ACCEPTED" {
				t.Fatalf("the first Session changed: %+v", got)
			}
			r.mustKeepItsOwnRecords(t, r.session, overlapDocument(t, "first"))
			r.mustKeepItsOwnRecords(t, second, overlapDocument(t, document))
		})
	}
}

// The overlapping records differ only in the evidence reference, so only the evidence can tell their rows apart.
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
