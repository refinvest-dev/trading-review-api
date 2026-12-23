package importcreate_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The ledger, immutability triggers, supplement and ACK outbox Core V5, V8, V9 and V22 add. The admission fixture's stand-in for the
// revision table is replaced.
const publicationSchema = `
ALTER TABLE trading_import_sessions ADD COLUMN IF NOT EXISTS accepted_at timestamptz;
DROP TABLE IF EXISTS trading_ledger_revisions;
CREATE TABLE trading_ledger_revisions (
    id uuid PRIMARY KEY, run_id uuid NOT NULL UNIQUE REFERENCES trading_normalization_runs(id),
    trading_book_id bigint NOT NULL REFERENCES trading_books(id),
    import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id),
    revision_number bigint NOT NULL CHECK (revision_number >= 1), input_set_hash char(64) NOT NULL,
    input_hash_specification_version varchar(100) NOT NULL, input_identity_json jsonb NOT NULL,
    target_version_set_json jsonb NOT NULL, result_schema_version varchar(100) NOT NULL,
    result_hash_specification_version varchar(100) NOT NULL, result_hash char(64) NOT NULL,
    ledger_content_hash char(64) NOT NULL, reconciliation_manifest_hash char(64) NOT NULL,
    reconciliation_manifest_json jsonb NOT NULL, coverage_json jsonb NOT NULL, capability_json jsonb NOT NULL,
    quality_report_json jsonb NOT NULL, counts_json jsonb NOT NULL, section_digests_json jsonb NOT NULL,
    published_at timestamptz NOT NULL, UNIQUE (trading_book_id, revision_number),
    UNIQUE (trading_book_id, input_set_hash, target_version_set_json, result_schema_version,
        result_hash_specification_version),
    UNIQUE (id, trading_book_id));
CREATE TABLE trading_source_evidence_snapshots (
    trading_book_id bigint NOT NULL REFERENCES trading_books(id),
    import_session_id bigint NOT NULL REFERENCES trading_import_sessions(id), snapshot_id text NOT NULL,
    source_artifact_id bigint NOT NULL REFERENCES trading_source_artifacts(id),
    source_row_number bigint NOT NULL CHECK (source_row_number >= 1),
    evidence_schema_version varchar(100) NOT NULL, masking_policy_version varchar(100) NOT NULL,
    evidence_json jsonb NOT NULL, PRIMARY KEY (trading_book_id, snapshot_id),
    UNIQUE (source_artifact_id, source_row_number, evidence_schema_version));
CREATE TABLE trading_records (
    trading_book_id bigint NOT NULL REFERENCES trading_books(id), record_id text NOT NULL,
    source_evidence_snapshot_id text NOT NULL, record_hash char(64) NOT NULL, record_json jsonb NOT NULL,
    PRIMARY KEY (trading_book_id, record_id, source_evidence_snapshot_id),
    UNIQUE (trading_book_id, source_evidence_snapshot_id, record_hash),
    FOREIGN KEY (trading_book_id, source_evidence_snapshot_id)
        REFERENCES trading_source_evidence_snapshots(trading_book_id, snapshot_id));
CREATE TABLE trading_ledger_revision_records (
    revision_id uuid NOT NULL, trading_book_id bigint NOT NULL, record_id text NOT NULL,
    semantic_order_key text NOT NULL, source_evidence_snapshot_id text NOT NULL, PRIMARY KEY (revision_id, record_id),
    FOREIGN KEY (revision_id, trading_book_id) REFERENCES trading_ledger_revisions(id, trading_book_id),
    FOREIGN KEY (trading_book_id, record_id, source_evidence_snapshot_id)
        REFERENCES trading_records(trading_book_id, record_id, source_evidence_snapshot_id));
CREATE TABLE trading_ledger_review_units (
    revision_id uuid NOT NULL REFERENCES trading_ledger_revisions(id) ON DELETE CASCADE,
    review_unit_id text NOT NULL, unit_json jsonb NOT NULL, PRIMARY KEY (revision_id, review_unit_id));
CREATE TABLE trading_ledger_allocations (
    revision_id uuid NOT NULL, allocation_id text NOT NULL, review_unit_id text NOT NULL, record_id text NOT NULL,
    allocation_json jsonb NOT NULL, PRIMARY KEY (revision_id, allocation_id),
    FOREIGN KEY (revision_id, review_unit_id) REFERENCES trading_ledger_review_units(revision_id, review_unit_id),
    FOREIGN KEY (revision_id, record_id) REFERENCES trading_ledger_revision_records(revision_id, record_id));
CREATE FUNCTION trading_reject_published_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Published trading ledger data is immutable'; END; $$;
CREATE TRIGGER revision_no_update BEFORE UPDATE ON trading_ledger_revisions
    FOR EACH ROW EXECUTE FUNCTION trading_reject_published_update();
CREATE TRIGGER record_no_update BEFORE UPDATE ON trading_records
    FOR EACH ROW EXECUTE FUNCTION trading_reject_published_update();
CREATE TABLE trading_ledger_analytics_supplement (
    revision_id uuid NOT NULL REFERENCES trading_ledger_revisions(id) ON DELETE CASCADE,
    review_unit_id text NOT NULL, engine_input_json jsonb NOT NULL, PRIMARY KEY (revision_id, review_unit_id),
    FOREIGN KEY (revision_id, review_unit_id) REFERENCES trading_ledger_review_units(revision_id, review_unit_id));
CREATE TRIGGER supplement_no_update BEFORE UPDATE ON trading_ledger_analytics_supplement
    FOR EACH ROW EXECUTE FUNCTION trading_reject_published_update();
CREATE TABLE trading_normalization_ack_dispatches (
    id uuid PRIMARY KEY, run_id uuid NOT NULL, core_import_session_id bigint NOT NULL,
    compute_job_id varchar(160) NOT NULL, payload_id varchar(160) NOT NULL, payload_sha256 char(64) NOT NULL,
    result_hash char(64) NOT NULL, attempt_token uuid NOT NULL, deletion_generation bigint NOT NULL,
    current_deletion_generation bigint,
    disposition varchar(20) NOT NULL CHECK (disposition IN ('PERSISTED','DISCARDED_STALE')),
    idempotency_key char(64) NOT NULL UNIQUE, retry_policy_json jsonb NOT NULL,
    payload_expires_at timestamptz NOT NULL,
    status varchar(20) NOT NULL CHECK (status IN ('PENDING','ACKNOWLEDGED','TERMINAL_FAILURE')),
    attempt_count integer NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL, lease_owner uuid,
    lease_expires_at timestamptz, last_failure_code varchar(80), created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL, UNIQUE (run_id, payload_id, disposition));`

func (r resultRig) ddl(t *testing.T, statement string) {
	t.Helper()
	if _, err := r.pool.Exec(r.ctx, statement); err != nil {
		t.Fatal(err)
	}
}

func (r resultRig) pause(t *testing.T, paused bool) {
	t.Helper()
	if _, err := r.pool.Exec(r.ctx, `UPDATE trading_normalization_transition SET paused=$1`, paused); err != nil {
		t.Fatal(err)
	}
}

func (r resultRig) count(t *testing.T, query string) int {
	t.Helper()
	var n int
	if err := r.pool.QueryRow(r.ctx, query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// mustHavePublishedNothing checks that no part of a publication is visible.
func (r resultRig) mustHavePublishedNothing(t *testing.T) {
	t.Helper()
	if n := r.count(t, `SELECT
  (SELECT count(*) FROM trading_ledger_revisions)+(SELECT count(*) FROM trading_records)
 +(SELECT count(*) FROM trading_source_evidence_snapshots)+(SELECT count(*) FROM trading_normalization_ack_dispatches)
 +(SELECT count(*) FROM trading_books WHERE latest_ledger_revision_id IS NOT NULL)
 +(SELECT count(*) FROM trading_import_sessions WHERE status='ACCEPTED')`); n != 0 {
		t.Fatal("a publication is partly visible", n)
	}
}

type delivery struct {
	status, disposition, failure string
	attempts                     int
	leased                       bool
}

func (r resultRig) ack(t *testing.T) delivery {
	t.Helper()
	var d delivery
	if err := r.pool.QueryRow(r.ctx, `SELECT status,disposition,COALESCE(last_failure_code,''),attempt_count,
lease_owner IS NOT NULL FROM trading_normalization_ack_dispatches`).
		Scan(&d.status, &d.disposition, &d.failure, &d.attempts, &d.leased); err != nil {
		t.Fatal(err)
	}
	return d
}

func (r resultRig) mustDeliver(t *testing.T, want bool) {
	t.Helper()
	handled, err := r.deliver(r.ctx)
	if err != nil || handled != want {
		t.Fatalf("deliver = %v, %v; want %v", handled, err, want)
	}
}

func (r resultRig) ackDue(t *testing.T) {
	t.Helper()
	r.exec(t, `UPDATE trading_normalization_ack_dispatches SET next_attempt_at=now()-interval '1 second'`)
}

func TestPublicationMakesTheWholeRevisionVisibleOnce(t *testing.T) {
	r := newResultRig(t)
	r.mustReceive(t, true)

	got := r.received(t)
	if got.dispatch != "PUBLISHED" || got.session != "ACCEPTED" || got.staging != "" || got.leased || got.items != 0 {
		t.Fatalf("%+v", got)
	}
	document := r.results.document
	for table, section := range map[string]string{"trading_records": "canonicalRecords",
		"trading_ledger_revision_records":   "canonicalRecords",
		"trading_source_evidence_snapshots": "sourceEvidenceSnapshots"} {
		if n := r.count(t, `SELECT count(*) FROM `+table); n != len(items(document[section])) || n == 0 {
			t.Fatal(table, n)
		}
	}
	manifest := document["reconciliationManifest"].(object)
	allocations := 0
	for _, unit := range items(manifest["reviewUnits"]) {
		allocations += len(unit["allocations"].([]any))
	}
	if r.count(t, `SELECT count(*) FROM trading_ledger_review_units`) != len(items(manifest["reviewUnits"])) ||
		r.count(t, `SELECT count(*) FROM trading_ledger_allocations`) != allocations || allocations == 0 {
		t.Fatal("review units or allocations differ")
	}

	// The assembled manifest still hashes to the announced value.
	var stored, announced string
	if err := r.pool.QueryRow(r.ctx, `SELECT reconciliation_manifest_json::text,reconciliation_manifest_hash
FROM trading_ledger_revisions`).Scan(&stored, &announced); err != nil {
		t.Fatal(err)
	}
	decoded, err := canonicaljson.Decode(stored)
	if err != nil {
		t.Fatal(err)
	}
	delete(decoded.(object), "manifestHash")
	normalized, err := domain.Normalize(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if sum, err := canonicaljson.Hash(normalized); err != nil || sum != announced || sum != manifest["manifestHash"] {
		t.Fatal("manifest hash", sum, announced, err)
	}

	if n := r.count(t, `SELECT count(*) FROM trading_books b
JOIN trading_ledger_revisions v ON v.id=b.latest_ledger_revision_id
JOIN trading_import_sessions s ON s.created_ledger_revision_id=v.id
JOIN trading_normalization_runs n ON n.id=v.run_id
JOIN trading_normalization_attempts a ON a.run_id=n.id
WHERE v.revision_number=1 AND n.status='PUBLISHED' AND a.result_category='PUBLISHED' AND s.accepted_at=v.published_at
  AND (SELECT bool_and(raw_expires_at=v.published_at+interval '7 days') FROM trading_source_artifacts
       WHERE import_session_id=s.id)`); n != 1 {
		t.Fatal("pointers, states or raw retention differ")
	}
	if d := r.ack(t); d.status != "PENDING" || d.disposition != "PERSISTED" {
		t.Fatalf("%+v", d)
	}
	if n := r.count(t, `SELECT count(*) FROM trading_ledger_analytics_supplement`); n != 0 {
		t.Fatal("a V1 Revision has supplement rows", n)
	}
	r.due(t)
	r.mustReceive(t, false)
}

// V1 publication does not touch the supplement table, so it needs neither the table nor a grant on it.
func TestPublicationOfV1NeedsNoSupplementTable(t *testing.T) {
	r := newResultRig(t)
	r.ddl(t, `DROP TABLE trading_ledger_analytics_supplement`)
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "PUBLISHED" || got.session != "ACCEPTED" {
		t.Fatalf("%+v", got)
	}
}

func TestPublicationFailureLeavesNothingAndRetries(t *testing.T) {
	r := newResultRig(t)
	r.ddl(t, `CREATE FUNCTION refuse_allocation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'injected'; END; $$`)
	r.ddl(t, `CREATE TRIGGER refuse_allocation BEFORE INSERT ON trading_ledger_allocations
FOR EACH ROW EXECUTE FUNCTION refuse_allocation()`)
	r.mustReceive(t, true)
	r.mustHavePublishedNothing(t)
	if got := r.received(t); got.dispatch != "RESULT_READY" || got.last != "TEMPORARY_DEPENDENCY_FAILURE" ||
		got.session != "VALIDATING" || got.leased {
		t.Fatalf("%+v", got)
	}

	r.ddl(t, `DROP TRIGGER refuse_allocation ON trading_ledger_allocations`)
	r.due(t)
	r.mustReceive(t, true)
	if got := r.received(t); got.session != "ACCEPTED" || r.results.fetches != 1 {
		t.Fatalf("%+v fetches=%d", got, r.results.fetches)
	}
}

func TestPublicationRefusesAnIdentityWithOtherContent(t *testing.T) {
	r := newResultRig(t)
	snapshot := items(r.results.document["sourceEvidenceSnapshots"])[0]
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO trading_source_evidence_snapshots
SELECT s.trading_book_id,s.id,$1,a.id,999999,'EVIDENCE_V1','MASKING_V1','{}'
FROM trading_import_sessions s JOIN trading_source_artifacts a ON a.import_session_id=s.id
ORDER BY a.id LIMIT 1`, snapshot["snapshotId"]); err != nil {
		t.Fatal(err)
	}
	r.mustReceive(t, true)
	r.mustFail(t, "RESULT_ITEM_CONFLICT")
	if n := r.count(t, `SELECT (SELECT count(*) FROM trading_ledger_revisions)
+(SELECT count(*) FROM trading_normalization_ack_dispatches)`); n != 0 {
		t.Fatal("published despite the conflict")
	}
}

func TestPublicationRefusesARecordRowWithOtherContent(t *testing.T) {
	r := newResultRig(t)
	record := items(r.results.document["canonicalRecords"])[0]
	evidence := record["sourceEvidenceSnapshotId"]
	for _, snapshot := range items(r.results.document["sourceEvidenceSnapshots"]) {
		if snapshot["snapshotId"] != evidence {
			continue
		}
		// The evidence is the very row publication would write, so only the record can be refused.
		if _, err := r.pool.Exec(r.ctx, `INSERT INTO trading_source_evidence_snapshots
SELECT s.trading_book_id,s.id,$1,($2::jsonb->>'coreArtifactId')::bigint,($2::jsonb->>'sourceRowNumber')::bigint,
  'EVIDENCE_V1','MASKING_V1',$2::jsonb FROM trading_import_sessions s`, evidence, string(encode(t, snapshot))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO trading_records
SELECT trading_book_id,$1,snapshot_id,repeat('0',64),'{}' FROM trading_source_evidence_snapshots`,
		record["recordId"]); err != nil {
		t.Fatal(err)
	}
	r.mustReceive(t, true)
	r.mustFail(t, "RESULT_ITEM_CONFLICT")
	if n := r.count(t, `SELECT (SELECT count(*) FROM trading_ledger_revisions)
+(SELECT count(*) FROM trading_normalization_ack_dispatches)`); n != 0 {
		t.Fatal("published despite the conflict")
	}
}

func TestPublicationWaitsForThePausedTransition(t *testing.T) {
	r := newResultRig(t)
	r.pause(t, true)
	r.mustReceive(t, true)
	r.mustHavePublishedNothing(t)
	if got := r.received(t); got.staging != "VALIDATED" || got.dispatch != "RESULT_READY" ||
		got.last != "NORMALIZATION_TRANSITION_PAUSED" || got.leased {
		t.Fatalf("%+v", got)
	}
	// A verified result is not claimed again while the pause lasts.
	r.due(t)
	r.mustReceive(t, false)

	r.pause(t, false)
	r.mustReceive(t, true)
	if got := r.received(t); got.session != "ACCEPTED" || r.results.fetches != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestPublicationWaitsForExpiredRawFiles(t *testing.T) {
	r := newResultRig(t)
	r.exec(t, `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 second'`)
	r.mustReceive(t, true)
	r.mustHavePublishedNothing(t)
	if got := r.received(t); got.last != "SOURCE_ARTIFACT_EXPIRED" || got.staging != "VALIDATED" || got.leased {
		t.Fatalf("%+v", got)
	}
}

func TestDeletedScopeDiscardsTheResultAndSaysSo(t *testing.T) {
	for name, staged := range map[string]bool{"before download": false, "after verification": true} {
		t.Run(name, func(t *testing.T) {
			r := newResultRig(t)
			if staged {
				r.pause(t, true)
				r.mustReceive(t, true)
				r.pause(t, false)
				r.due(t)
			}
			r.exec(t, `UPDATE trading_import_sessions SET deletion_generation=deletion_generation+1,deletion_pending=true`)
			r.mustReceive(t, true)
			r.mustHavePublishedNothingButTheDiscard(t)
			if r.results.lookups != 1 || r.results.fetches != map[bool]int{false: 0, true: 1}[staged] {
				t.Fatal(r.results.lookups, r.results.fetches)
			}

			r.mustDeliver(t, true)
			sent := r.results.acks[0]
			if sent.body["disposition"] != "DISCARDED_STALE" || sent.body["currentDeletionGeneration"] != float64(1) ||
				sent.body["deletionGeneration"] != float64(0) || sent.body["discardedAt"] == nil ||
				sent.body["persistedAt"] != nil {
				t.Fatalf("%v", sent.body)
			}
			if d := r.ack(t); d.status != "ACKNOWLEDGED" {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func (r resultRig) mustHavePublishedNothingButTheDiscard(t *testing.T) {
	t.Helper()
	got := r.received(t)
	if got.dispatch != "OBSOLETE" || got.staging != "" || got.failure != "" || got.leased ||
		r.count(t, `SELECT count(*) FROM trading_ledger_revisions`) != 0 ||
		r.count(t, `SELECT count(*) FROM trading_normalization_runs WHERE status='OBSOLETE'`) != 1 {
		t.Fatalf("%+v", got)
	}
	if d := r.ack(t); d.status != "PENDING" || d.disposition != "DISCARDED_STALE" {
		t.Fatalf("%+v", d)
	}
}

func TestDeletedScopeWithoutADescriptorIsRetriedThenClosed(t *testing.T) {
	r := newResultRig(t)
	r.exec(t, `UPDATE trading_import_sessions SET deletion_generation=deletion_generation+1,deletion_pending=true`)
	r.results.lookup = http.StatusBadGateway
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "RESULT_READY" || got.leased {
		t.Fatalf("%+v", got)
	}
	r.results.lookup = http.StatusNotFound
	r.due(t)
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "OBSOLETE" ||
		r.count(t, `SELECT count(*) FROM trading_normalization_ack_dispatches`) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestAcknowledgementIsDeliveredWithOneKeyAndBody(t *testing.T) {
	r := newResultRig(t)
	r.mustReceive(t, true)
	r.results.acknowledge = func(n int) int {
		if n == 1 {
			return http.StatusBadGateway
		}
		return http.StatusNoContent
	}
	// A pause holds publication only.
	r.pause(t, true)
	r.mustDeliver(t, true)
	if d := r.ack(t); d.status != "PENDING" || d.failure != "TEMPORARY_DEPENDENCY_FAILURE" || d.leased {
		t.Fatalf("%+v", d)
	}
	r.ackDue(t)
	r.mustDeliver(t, true)
	r.mustDeliver(t, false)

	first, second := r.results.acks[0], r.results.acks[1]
	sum := sha256.Sum256([]byte(first.body["payloadId"].(string)))
	if first.key != second.key || len(first.key) != len(hex.EncodeToString(sum[:])) || first.path != second.path ||
		string(encode(t, first.body)) != string(encode(t, second.body)) {
		t.Fatal("the delivery changed between tries")
	}
	if _, err := time.Parse(time.RFC3339Nano, first.body["persistedAt"].(string)); err != nil ||
		first.body["disposition"] != "PERSISTED" || first.body["discardedAt"] != nil {
		t.Fatalf("%v", first.body)
	}
	if d := r.ack(t); d.status != "ACKNOWLEDGED" || d.attempts != 2 || d.failure != "" {
		t.Fatalf("%+v", d)
	}
}

func TestAcknowledgementThatCannotBeDeliveredKeepsTheRevision(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		want   string
	}{
		"conflict": {http.StatusConflict, "RESULT_HASH_MISMATCH"},
		"missing":  {http.StatusNotFound, "RESULT_NOT_AVAILABLE"},
		"refused":  {http.StatusBadRequest, "INTERNAL_ERROR"},
		"budget":   {http.StatusBadGateway, "RESULT_NOT_AVAILABLE"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultRig(t)
			r.mustReceive(t, true)
			r.results.acknowledge = func(int) int { return tc.status }
			for range 10 {
				r.mustDeliver(t, true)
				if r.ack(t).status != "PENDING" {
					break
				}
				r.ackDue(t)
			}
			if d := r.ack(t); d.status != "TERMINAL_FAILURE" || d.failure != tc.want {
				t.Fatalf("%+v", d)
			}
			r.mustDeliver(t, false)
			if got := r.received(t); got.session != "ACCEPTED" || got.dispatch != "PUBLISHED" {
				t.Fatalf("%+v", got)
			}
		})
	}
}
