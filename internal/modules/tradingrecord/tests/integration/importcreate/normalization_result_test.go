package importcreate_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/testsupport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The staging tables and result counter Core V5 to V7 add.
const resultSchema = `
ALTER TABLE trading_normalization_dispatches ADD COLUMN IF NOT EXISTS result_attempt_count integer NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS trading_normalization_result_staging (
    run_id uuid PRIMARY KEY REFERENCES trading_normalization_runs(id),
    payload_id varchar(160) NOT NULL, compute_job_id varchar(160) NOT NULL, attempt_token uuid NOT NULL,
    deletion_generation bigint NOT NULL, transport_sha256 char(64) NOT NULL,
    byte_size bigint NOT NULL CHECK (byte_size > 0), payload_expires_at timestamptz NOT NULL,
    result_hash char(64) NOT NULL, result_schema_version varchar(100) NOT NULL,
    result_hash_specification_version varchar(100) NOT NULL,
    state varchar(20) NOT NULL CHECK (state IN ('RECEIVING','VALIDATED','OBSOLETE','FAILED')),
    counts_json jsonb NOT NULL, section_digests_json jsonb NOT NULL, manifest_hash char(64) NOT NULL, base_json jsonb,
    result_delivery_policy_version varchar(100), content_encoding varchar(30),
    created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL, validated_at timestamptz, UNIQUE (run_id, result_hash));
CREATE TABLE IF NOT EXISTS trading_normalization_staged_items (
    run_id uuid NOT NULL REFERENCES trading_normalization_result_staging(run_id) ON DELETE CASCADE,
    section_type varchar(40) NOT NULL, item_identity text NOT NULL, item_sha256 char(64) NOT NULL,
    item_json jsonb NOT NULL, item_sort_key text, PRIMARY KEY (run_id, section_type, item_identity));`

const vectorPath = "../../../normalization/internal/adapter/compute/testdata/result-integrity-v1.json"

type object = map[string]any

func items(value any) []object {
	var out []object
	for _, item := range value.([]any) {
		out = append(out, item.(object))
	}
	return out
}

// sectionHash hashes a collection the way the oracle does: by identity, after the public ordering and projection.
func sectionHash(t *testing.T, section, identity, omit string, members []object) string {
	t.Helper()
	sorted := slices.Clone(members)
	slices.SortFunc(sorted, func(a, b object) int { return strings.Compare(a[identity].(string), b[identity].(string)) })
	values := []any{}
	for _, member := range sorted {
		value, err := testsupport.StageValue(section, member)
		if err != nil {
			t.Fatal(err)
		}
		delete(value.(object), omit)
		values = append(values, value)
	}
	sum, err := canonicaljson.Hash(values)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// resultFor rebinds the Compute oracle to the submitted job.
func resultFor(t *testing.T, create sentCreate, jobID, token string) object {
	t.Helper()
	raw, err := os.ReadFile(vectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Payload json.RawMessage `json:"terminalPayload"`
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	decoded, err := canonicaljson.Decode(string(vector.Payload))
	if err != nil {
		t.Fatal(err)
	}
	return rebind(t, decoded.(object), create, jobID, token)
}

// rebind binds a terminal payload to the submitted job and recomputes the hashes that binding changes.
func rebind(t *testing.T, document object, create sentCreate, jobID, token string) object {
	t.Helper()
	identity := create.body["inputIdentity"].(object)
	target := identity["targetVersionSet"].(object)
	for name, value := range map[string]any{
		"jobId": jobID, "coreLogicalJobId": create.body["coreLogicalJobId"],
		"coreNormalizationRunId": create.body["coreNormalizationRunId"],
		"coreImportSessionId":    create.body["coreImportSessionId"], "attemptToken": token,
		"deletionGeneration": json.Number("0"), "inputSetHash": create.body["expectedInputSetHash"],
		"hashSpecificationVersion": identity["hashSpecificationVersion"], "targetVersionSet": target,
	} {
		document[name] = value
	}
	if generation, ok := create.body["deletionGeneration"].(float64); ok {
		document["deletionGeneration"] = json.Number(jsonNumber(generation))
	}

	artifacts := identity["artifactsByRole"].(object)
	for _, snapshot := range items(document["sourceEvidenceSnapshots"]) {
		snapshot["coreArtifactId"] = artifacts[snapshot["artifactRole"].(string)].(object)["artifactId"]
	}
	manifest := document["reconciliationManifest"].(object)
	hashes := object{}
	for role, artifact := range artifacts {
		hashes[role] = artifact.(object)["sha256"]
	}
	manifest["sourceArtifactHashesByRole"] = hashes
	manifest["inputSetHash"] = document["inputSetHash"]
	manifest["versionSetHash"] = target["versionSetHash"]

	ordered := maps(manifest)
	delete(ordered, "manifestHash")
	for name, section := range map[string][2]string{"reviewUnits": {sectionReviewUnits, "reviewUnitId"},
		"reconciliationMatches": {sectionReconciliationMatches, "matchId"},
		"reconciliationIssues":  {sectionReconciliationIssues, "issueId"}} {
		members := items(manifest[name])
		slices.SortFunc(members, func(a, b object) int { return strings.Compare(a[section[1]].(string), b[section[1]].(string)) })
		values := []any{}
		for _, member := range members {
			value, err := testsupport.StageValue(section[0], member)
			if err != nil {
				t.Fatal(err)
			}
			values = append(values, value)
		}
		ordered[name] = values
	}
	stagedManifest, err := testsupport.StageManifest(ordered)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := testsupport.Normalize(stagedManifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestHash, err := canonicaljson.Hash(normalized)
	if err != nil {
		t.Fatal(err)
	}
	manifest["manifestHash"] = manifestHash

	digests := document["sectionDigests"].([]any)
	for _, digest := range digests {
		entry := digest.(object)
		switch entry["sectionType"] {
		case sectionReconciliationManifest:
			entry["sectionHash"] = manifestHash
		case sectionSourceEvidenceSnapshots:
			entry["sectionHash"] = sectionHash(t, sectionSourceEvidenceSnapshots, "snapshotId", "capturedAt",
				items(document["sourceEvidenceSnapshots"]))
		}
	}
	digestManifest := document["resultDigestManifest"].(object)
	digestManifest["inputSetHash"] = document["inputSetHash"]
	digestManifest["inputHashSpecificationVersion"] = document["hashSpecificationVersion"]
	digestManifest["targetVersionSet"] = target
	digestManifest["sectionDigests"] = digests
	digestManifest["reconciliationManifestHash"] = manifestHash
	resultHash, err := canonicaljson.Hash(digestManifest)
	if err != nil {
		t.Fatal(err)
	}
	document["resultHash"] = resultHash
	return document
}

func maps(source object) object {
	out := object{}
	for key, value := range source {
		out[key] = value
	}
	return out
}

func jsonNumber(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

// fakeResults serves the descriptor and payload of the completed job.
type fakeResults struct {
	jobs     http.Handler
	mu       sync.Mutex
	document object
	payload  []byte
	lookups  int
	fetches  int
	acks     []sentAck
	// describe edits the descriptor; transfer may answer a payload request itself by returning true; lookup and
	// acknowledge answer with the returned status instead of the default when it is not zero.
	lookup      int
	acknowledge func(delivery int) int
	describe    func(object)
	transfer    func(fetch int, w http.ResponseWriter) bool
}

func (f *fakeResults) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/acknowledgement"):
		ack := sentAck{path: r.URL.Path, key: r.Header.Get("Idempotency-Key")}
		_ = json.NewDecoder(r.Body).Decode(&ack.body)
		f.acks = append(f.acks, ack)
		status := http.StatusNoContent
		if f.acknowledge != nil {
			status = f.acknowledge(len(f.acks))
		}
		w.WriteHeader(status)
	case strings.HasSuffix(r.URL.Path, "/result"):
		f.lookups++
		if f.lookup != 0 {
			w.WriteHeader(f.lookup)
			return
		}
		d := f.document
		sum := sha256.Sum256(f.payload)
		descriptor := object{"transportMode": "SINGLE_RESOURCE",
			"mediaType": "application/vnd.refinvest.trading-normalization+json",
			"payloadId": "payload-1", "byteSize": len(f.payload), "payloadSha256": hex.EncodeToString(sum[:]),
			"expiresAt": "2099-01-01T00:00:00.123456+00:00", "contentEncoding": "identity",
			"resultDeliveryPolicyVersion": "RESULT_DELIVERY_V1", "reconciliationManifestHash": d["reconciliationManifest"].(object)["manifestHash"]}
		for _, name := range []string{"jobId", "coreLogicalJobId", "coreNormalizationRunId", "attemptToken",
			"deletionGeneration", "inputSetHash", "hashSpecificationVersion", "targetVersionSet", "resultSchemaVersion",
			"resultHashSpecificationVersion", "counts", "sectionDigests", "resultHash"} {
			descriptor[name] = d[name]
		}
		if f.describe != nil {
			f.describe(descriptor)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(descriptor)
	case strings.HasPrefix(r.URL.Path, "/trading-review/terminal-payloads/"):
		f.fetches++
		if f.transfer != nil && f.transfer(f.fetches, w) {
			return
		}
		w.Header().Set("Content-Type", "application/vnd.refinvest.trading-normalization+json; charset=utf-8")
		w.Header().Set("Content-Encoding", "identity")
		_, _ = w.Write(f.payload)
	default:
		f.jobs.ServeHTTP(w, r)
	}
}

type sentAck struct {
	path, key string
	body      object
}

type resultRig struct {
	pollRig
	results   *fakeResults
	workspace string
	receive   func(context.Context) (bool, error)
	deliver   func(context.Context) (bool, error)
}

// newResultRig drives the submitted job to RESULT_READY and prepares its terminal payload.
func newResultRig(t *testing.T, prepare ...func(*testing.T, dispatchRig)) resultRig {
	t.Helper()
	return newResultRigAdmitting(t, normalizationrun.ResultPinV1, prepare...)
}

func newResultRigAdmitting(t *testing.T, pin normalizationrun.ResultPin, prepare ...func(*testing.T, dispatchRig)) resultRig {
	t.Helper()
	r := resultRig{pollRig: newPollRigAdmitting(t, pin, prepare...), workspace: t.TempDir()}
	if _, err := r.pool.Exec(r.ctx, resultSchema+publicationSchema); err != nil {
		t.Fatal("prepare isolated result schema:", err)
	}
	for _, name := range []string{"control", "data"} {
		if err := os.Mkdir(filepath.Join(r.workspace, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	jobID := r.current(t).job
	r.jobs.job(jobID).status = "COMPLETED"
	r.next(t)
	create := r.compute.requests()[0]
	r.results = &fakeResults{jobs: r.jobs, document: resultFor(t, create, jobID, r.jobs.job(jobID).token)}
	r.results.payload = encode(t, r.results.document)
	r.compute.jobs = r.results

	roots := x509.NewCertPool()
	roots.AddCert(r.server.Certificate())
	receive, closeReceive, err := normalization.NewReceiver(r.pool, r.runner, normalization.ResultOptions{
		ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: 5 * time.Second, Lease: 5 * time.Minute, WorkspaceRoot: r.workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeReceive)
	r.receive = receive
	acknowledge, closeAcknowledge, err := normalization.NewAcknowledger(r.pool, normalization.AckOptions{
		ComputeOrigin: r.server.URL, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return "test-internal-key", nil },
		RequestTimeout: 5 * time.Second, Lease: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeAcknowledge)
	r.deliver = acknowledge
	r.due(t)
	return r
}

func encode(t *testing.T, document object) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(document); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (r resultRig) mustReceive(t *testing.T, want bool) {
	t.Helper()
	handled, err := r.receive(r.ctx)
	if err != nil || handled != want {
		t.Fatalf("receive = %v, %v; want %v", handled, err, want)
	}
}

type received struct {
	dispatch, session, failure, last, staging string
	leased                                    bool
	items                                     int
}

func (r resultRig) received(t *testing.T) received {
	t.Helper()
	var s received
	if err := r.pool.QueryRow(r.ctx, `
SELECT d.status,s.status,COALESCE(s.failure_code,''),COALESCE(d.last_failure_code,''),
       COALESCE((SELECT state FROM trading_normalization_result_staging g WHERE g.run_id=d.run_id),''),
       d.lease_owner IS NOT NULL,(SELECT count(*) FROM trading_normalization_staged_items)
FROM trading_normalization_dispatches d JOIN trading_normalization_runs n ON n.id=d.run_id
JOIN trading_import_sessions s ON s.id=n.import_session_id`).
		Scan(&s.dispatch, &s.session, &s.failure, &s.last, &s.staging, &s.leased, &s.items); err != nil {
		t.Fatal(err)
	}
	return s
}

func (r resultRig) mustHaveNoSpool(t *testing.T) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(r.workspace, "data", "*", "*"))
	if err != nil || len(left) != 0 {
		t.Fatal("a temporary copy remains", left, err)
	}
}

func (r resultRig) mustFail(t *testing.T, code string) {
	t.Helper()
	got := r.received(t)
	if got.session != "PROCESSING_FAILED" || got.failure != code || got.dispatch != "TERMINAL_FAILURE" ||
		got.staging != "" || got.items != 0 {
		t.Fatalf("want %s: %+v", code, got)
	}
	r.mustHaveNoSpool(t)
}

func TestResultCompleteStageIsVerifiedAgainBeforePublication(t *testing.T) {
	r := newResultRig(t)
	r.pause(t, true)
	r.mustReceive(t, true)
	r.exec(t, `UPDATE trading_normalization_result_staging SET payload_expires_at=now()-interval '1 hour'`)
	r.pause(t, false)
	r.due(t)
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "PUBLISHED" || r.results.lookups != 1 || r.results.fetches != 1 {
		t.Fatalf("%+v", got)
	}

	// A changed row is noticed when the stage is verified again.
	changed := newResultRig(t)
	changed.pause(t, true)
	changed.mustReceive(t, true)
	changed.exec(t, `UPDATE trading_normalization_staged_items SET item_json=jsonb_set(item_json,'{instrumentId}','"other"')
WHERE section_type='CANONICAL_RECORDS'`)
	changed.pause(t, false)
	changed.due(t)
	changed.mustReceive(t, true)
	changed.mustFail(t, "RESULT_ITEM_CONFLICT")
}

func TestResultDescriptorIsRefusedBeforeAnyDownload(t *testing.T) {
	for name, tc := range map[string]struct {
		field string
		value any
		want  string
	}{
		"job":      {"jobId", "other", "INPUT_SET_HASH_MISMATCH"},
		"attempt":  {"attemptToken", "00000000-0000-4000-8000-0000000000ff", "INPUT_SET_HASH_MISMATCH"},
		"pin":      {"resultSchemaVersion", "OTHER", "RESULT_VERSION_PIN_MISMATCH"},
		"policy":   {"resultDeliveryPolicyVersion", "OTHER", "RESULT_SCHEMA_UNSUPPORTED"},
		"encoding": {"contentEncoding", "gzip", "RESULT_CONTENT_ENCODING_UNSUPPORTED"},
		"size":     {"byteSize", int64(1) << 40, "RESULT_PAYLOAD_LIMIT_EXCEEDED"},
		"expired":  {"expiresAt", "2000-01-01T00:00:00+00:00", "RESULT_NOT_AVAILABLE"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResultRig(t)
			r.results.describe = func(d object) { d[tc.field] = tc.value }
			r.mustReceive(t, true)
			r.mustFail(t, tc.want)
			if r.results.fetches != 0 {
				t.Fatal("downloaded a refused payload")
			}
		})
	}
}

func TestResultAlteredPayloadWithAMatchingTransportHashIsRefused(t *testing.T) {
	r := newResultRig(t)
	r.results.document["canonicalRecords"].([]any)[0].(object)["instrumentId"] = "other"
	r.results.payload = encode(t, r.results.document)
	r.mustReceive(t, true)
	r.mustFail(t, "RESULT_SECTION_HASH_MISMATCH")
}

func corrupt(payload *[]byte) func(int, http.ResponseWriter) bool {
	return func(_ int, w http.ResponseWriter) bool {
		w.Header().Set("Content-Type", "application/vnd.refinvest.trading-normalization+json")
		changed := bytes.Clone(*payload)
		changed[len(changed)-2] ^= 1
		_, _ = w.Write(changed)
		return true
	}
}

func TestResultTransportFaultAllowsOneMoreRead(t *testing.T) {
	r := newResultRig(t)
	bad := corrupt(&r.results.payload)
	r.results.transfer = func(fetch int, w http.ResponseWriter) bool { return fetch == 1 && bad(fetch, w) }
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "PUBLISHED" || r.results.fetches != 2 {
		t.Fatalf("%+v fetches=%d", got, r.results.fetches)
	}

	twice := newResultRig(t)
	twice.results.transfer = corrupt(&twice.results.payload)
	twice.mustReceive(t, true)
	twice.mustFail(t, "RESULT_TRANSPORT_HASH_MISMATCH")
	if twice.results.fetches != 2 {
		t.Fatal(twice.results.fetches)
	}
}

func TestResultSpentReReadSurvivesAnotherClaim(t *testing.T) {
	r := newResultRig(t)
	bad := corrupt(&r.results.payload)
	r.results.transfer = func(fetch int, w http.ResponseWriter) bool {
		if fetch == 2 {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return bad(fetch, w)
	}
	r.mustReceive(t, true)
	if got := r.received(t); got.last != "RESULT_TRANSPORT_HASH_MISMATCH" || got.dispatch != "RESULT_READY" ||
		got.leased || got.staging != "" {
		t.Fatalf("%+v", got)
	}
	r.due(t)
	r.mustReceive(t, true)
	r.mustFail(t, "RESULT_TRANSPORT_HASH_MISMATCH")
	if r.results.fetches != 3 {
		t.Fatal("the payload was read again", r.results.fetches)
	}
}

func TestResultInterruptedTransferIsRetriedWithinTheBudget(t *testing.T) {
	r := newResultRig(t)
	r.results.transfer = func(_ int, w http.ResponseWriter) bool {
		w.Header().Set("Content-Type", "application/vnd.refinvest.trading-normalization+json")
		w.Header().Set("Content-Length", jsonNumber(float64(len(r.results.payload))))
		_, _ = w.Write(r.results.payload[:100])
		// The response starts before the connection breaks.
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	r.mustReceive(t, true)
	if got := r.received(t); got.last != "RESULT_PAYLOAD_STREAM_ABORTED" || got.staging != "" || got.leased {
		t.Fatalf("%+v", got)
	}
	r.mustHaveNoSpool(t)

	for range 5 {
		r.due(t)
		if handled, err := r.receive(r.ctx); err != nil {
			t.Fatal(err)
		} else if !handled {
			break
		}
	}
	r.mustFail(t, "RESULT_PAYLOAD_STREAM_ABORTED")
}

func TestResultStoresNothingWithoutLeaseOrScope(t *testing.T) {
	r := newResultRig(t)
	r.results.transfer = func(int, http.ResponseWriter) bool {
		r.exec(t, `UPDATE trading_normalization_dispatches SET lease_owner='00000000-0000-4000-8000-00000000000a',
lease_expires_at=now()+interval '1 minute'`)
		return false
	}
	r.mustReceive(t, true)
	if got := r.received(t); got.staging != "" || got.items != 0 || got.dispatch != "RESULT_READY" || !got.leased {
		t.Fatalf("a stale claim wrote: %+v", got)
	}

	r.exec(t, `UPDATE trading_normalization_dispatches SET lease_owner=NULL,lease_expires_at=NULL`)
	r.results.transfer = func(int, http.ResponseWriter) bool {
		r.exec(t, `UPDATE trading_books SET status='DELETION_PENDING'`)
		return false
	}
	r.due(t)
	r.mustReceive(t, true)
	if got := r.received(t); got.dispatch != "OBSOLETE" || got.staging != "" || got.failure != "" {
		t.Fatalf("%+v", got)
	}
	r.mustHaveNoSpool(t)
}

func TestResultOfAnotherSchemaVersionIsNotClaimed(t *testing.T) {
	r := newResultRig(t)
	r.exec(t, `UPDATE trading_normalization_runs SET result_schema_version='TRADING_NORMALIZATION_RESULT_V3'`)
	r.mustReceive(t, false)
}

func TestResultIncompleteOrOlderStageIsReceivedAgain(t *testing.T) {
	r := newResultRig(t)
	r.pause(t, true)
	r.mustReceive(t, true)
	complete := r.received(t).items
	rewind := func(base string) {
		r.exec(t, `UPDATE trading_normalization_result_staging SET state='RECEIVING',validated_at=NULL,base_json=`+base)
		r.due(t)
	}

	// Rows without a base are an interrupted receipt: the same payload fills the gap.
	r.exec(t, `DELETE FROM trading_normalization_staged_items WHERE section_type='CANONICAL_RECORDS'`)
	rewind(`NULL`)
	r.mustReceive(t, true)
	if got := r.received(t); got.staging != "VALIDATED" || got.items != complete || r.results.fetches != 2 {
		t.Fatalf("%+v fetches=%d", got, r.results.fetches)
	}

	// A stage of another format is dropped with its rows, not completed by guessing.
	r.exec(t, `UPDATE trading_normalization_staged_items SET item_sort_key=NULL`)
	rewind(`jsonb_set(base_json,'{_coreStageFormat}','"STREAM_V1"')`)
	r.mustReceive(t, true)
	if got := r.received(t); got.staging != "VALIDATED" || got.items != complete || r.results.fetches != 3 {
		t.Fatalf("%+v fetches=%d", got, r.results.fetches)
	}
}
