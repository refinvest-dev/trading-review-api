package importcreate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/input"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// F1 of docs/design/analysis-first-unit.md on Revisions this service published itself.

const analysisVectorPath = "../../../../analysis/input/testdata/input-identity-v1.json"

// analysisArtifactDir keeps the built files when set, so Compute's input validation can read them.
const analysisArtifactDir = "TRADING_REVIEW_ANALYSIS_ARTIFACT_DIR"

type analysisFiles struct {
	result           analyticsinput.Result
	ledger, manifest []byte
}

// The schema names Compute's normalizer writes (trading_review/versions.py). The import profile of this rig pins
// synthetic ones.
const (
	producerCanonicalSchema  = "CANONICAL_TRADING_RECORD_V1"
	producerReviewUnitSchema = "FUTURES_POSITION_EPISODE_V1"
	producerManifestVersion  = "TRADING_RECONCILIATION_MANIFEST_V1"
)

// storeProducerNames rewrites the admitted Run, before anything is sent, to name its schemas as the producer does.
// Publication then copies them to the Revision the way it would in a deployment.
func storeProducerNames(t *testing.T, r dispatchRig) {
	t.Helper()
	const rename = `replace(replace(%s::text,'"CANONICAL_V1"','"'||$1||'"'),'"REVIEW_V1"','"'||$2||'"')::jsonb`
	r.exec(t, `UPDATE trading_normalization_runs SET
  input_identity_json=`+fmt.Sprintf(rename, "input_identity_json")+`,
  target_version_set_json=`+fmt.Sprintf(rename, "target_version_set_json"),
		producerCanonicalSchema, producerReviewUnitSchema)
	bindRunKeys(t, r, normalizationrun.ResultPinV2)
}

// publishedForAnalysis publishes a payload the Compute serializer wrote, under the producer's schema names.
func publishedForAnalysis(t *testing.T) (resultRig, string) {
	t.Helper()
	r := newResultRigAdmitting(t, normalizationrun.ResultPinV2, storeProducerNames)
	r.serve(t, documentOf(t, overlapV2Path, "first"), r.compute.requests()[0], r.current(t).job)
	r.mustReceive(t, true)
	r.mustBeAccepted(t, r.session)
	return r, r.revisionOf(t, r.session)
}

// mustCarryProducerNames keeps the files handed to Compute from silently falling back to the synthetic names.
func mustCarryProducerNames(t *testing.T, built analysisFiles) {
	t.Helper()
	ledger, manifest := decodedObject(t, built.ledger), decodedObject(t, built.manifest)
	got := []any{ledger["canonicalSchemaVersion"], ledger["reviewUnitSchemaVersion"], manifest["manifestVersion"]}
	if !slices.Equal(got, []any{producerCanonicalSchema, producerReviewUnitSchema, producerManifestVersion}) {
		t.Fatal("schema names", got)
	}
}

func (r resultRig) analysisReader(t *testing.T) analyticsrevision.Reader {
	t.Helper()
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := module.NewAnalyticsRevisionReader(r.runner)
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func analysisCommand(t *testing.T, revision string) analyticsinput.Command {
	t.Helper()
	raw, err := os.ReadFile(analysisVectorPath)
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Config   json.RawMessage `json:"analysisConfig"`
		Identity struct {
			Versions json.RawMessage `json:"targetVersionSet"`
		} `json:"inputIdentity"`
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	return analyticsinput.Command{
		OwnerID: strconv.FormatInt(owner, 10), RevisionID: revision,
		LedgerReferenceID: "ledger-ref", ManifestReferenceID: "manifest-ref",
		AnalysisConfigJSON: vector.Config, TargetVersionSetJSON: vector.Identity.Versions,
	}
}

func buildAnalysis(t *testing.T, ctx context.Context, reader analyticsrevision.Reader, size int,
	command analyticsinput.Command, ledger *bytes.Buffer,
) (analysisFiles, error) {
	t.Helper()
	build, err := input.NewBuilder(reader, input.Options{PageSize: size})
	if err != nil {
		t.Fatal(err)
	}
	var manifest bytes.Buffer
	result, err := build(ctx, command, ledger, &manifest)
	return analysisFiles{result: result, ledger: ledger.Bytes(), manifest: manifest.Bytes()}, err
}

func (r resultRig) mustBuildAnalysis(t *testing.T, revision string, size int) analysisFiles {
	t.Helper()
	built, err := buildAnalysis(t, r.ctx, r.analysisReader(t), size, analysisCommand(t, revision), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return built
}

func keepAnalysisFiles(t *testing.T, name string, built analysisFiles) {
	t.Helper()
	root := os.Getenv(analysisArtifactDir)
	if root == "" {
		return
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string][]byte{
		"ledger.json": built.ledger, "manifest.json": built.manifest,
		"identity.json": built.result.InputIdentityJSON, "config.json": built.result.AnalysisConfigJSON,
		"input-hash.txt": []byte(built.result.AnalysisInputHash),
	} {
		if err := os.WriteFile(filepath.Join(dir, file), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func decodedObject(t *testing.T, body []byte) object {
	t.Helper()
	decoded, err := canonicaljson.Decode(string(body))
	if err != nil {
		t.Fatal(err)
	}
	return decoded.(object)
}

func hashOf(t *testing.T, value any) string {
	t.Helper()
	sum, err := canonicaljson.Hash(value)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// F1-A03: the files carry the records and the manifest whose hashes the Revision stores.
func TestAnalysisInputOfAPublishedRevisionMatchesItsStoredHashes(t *testing.T) {
	r, revision := publishedForAnalysis(t)
	built := r.mustBuildAnalysis(t, revision, 2)
	mustCarryProducerNames(t, built)
	keepAnalysisFiles(t, "producer-names", built)

	var contentHash, manifestHash string
	var records, units int
	if err := r.pool.QueryRow(r.ctx, `SELECT ledger_content_hash,reconciliation_manifest_hash,
  (counts_json->>'canonicalRecordCount')::int,(counts_json->>'reviewUnitCount')::int
FROM trading_ledger_revisions WHERE id=$1::uuid`, revision).
		Scan(&contentHash, &manifestHash, &records, &units); err != nil {
		t.Fatal(err)
	}
	ledger := decodedObject(t, built.ledger)

	written := items(ledger["canonicalRecords"])
	ids := make([]string, len(written))
	for i, record := range written {
		ids[i] = record["recordId"].(string)
		delete(record, "recordHash")
	}
	members := r.count(t, `SELECT count(*) FROM trading_ledger_revision_records`)
	if len(written) != records || records != members || records < 3 || !slices.IsSorted(ids) {
		t.Fatal("records", len(written), records, members, ids)
	}
	if got := hashOf(t, ledger["canonicalRecords"]); got != contentHash || got != built.result.LedgerContentHash {
		t.Fatal("ledgerContentHash", got, contentHash)
	}

	manifest := decodedObject(t, built.manifest)
	delete(manifest, "manifestHash")
	if got := hashOf(t, manifest); got != manifestHash || got != built.result.ManifestHash {
		t.Fatal("manifestHash", got, manifestHash)
	}

	references := items(ledger["sourceEvidenceReferences"])
	inputs := items(ledger["reviewUnitEngineInputs"])
	if len(references) != records || len(inputs) != units || units == 0 {
		t.Fatal("references", len(references), "engine inputs", len(inputs), units)
	}
	for i, reference := range references {
		if reference["recordId"] != ids[i] || reference["snapshotId"] != written[i]["sourceEvidenceSnapshotId"] {
			t.Fatal("reference", i, reference)
		}
	}
	snapshots := map[any]bool{}
	for _, record := range written {
		snapshots[record["sourceEvidenceSnapshotId"]] = true
	}
	t.Logf("records %d, evidence snapshots %d, references %d, review units %d", records, len(snapshots),
		len(references), units)
}

// F1-A07: the same Revision gives the same bytes and hashes, however it is paged.
func TestAnalysisInputIsTheSameOnEveryRebuild(t *testing.T) {
	r, revision := publishedForAnalysis(t)
	first := r.mustBuildAnalysis(t, revision, 1)

	for _, size := range []int{1, 3, 0} {
		again := r.mustBuildAnalysis(t, revision, size)
		if !bytes.Equal(again.ledger, first.ledger) || !bytes.Equal(again.manifest, first.manifest) ||
			again.result.AnalysisInputHash != first.result.AnalysisInputHash ||
			again.result.AnalysisConfigHash != first.result.AnalysisConfigHash ||
			!bytes.Equal(again.result.InputIdentityJSON, first.result.InputIdentityJSON) {
			t.Fatal("page size", size, again.result.AnalysisInputHash, first.result.AnalysisInputHash)
		}
	}
}

// F1-A06: a Revision without a review unit still gives both files. The payload is the synthetic V2 oracle without
// its unit, under the producer's names: taking the unit out of the serialized one leaves matches that name it.
func TestAnalysisInputOfARevisionWithoutReviewUnits(t *testing.T) {
	empty := withoutReviewUnits(t)
	r := newResultV2Rig(t, func(d object) {
		empty(d)
		d["reconciliationManifest"].(object)["manifestVersion"] = producerManifestVersion
	}, storeProducerNames)
	r.mustReceive(t, true)
	built := r.mustBuildAnalysis(t, r.revisionOf(t, r.session), 0)
	mustCarryProducerNames(t, built)
	keepAnalysisFiles(t, "producer-names-no-review-unit", built)

	units := items(decodedObject(t, built.ledger)["reviewUnitEngineInputs"])
	if len(units) != 0 || r.count(t, `SELECT count(*) FROM trading_ledger_review_units`) != 0 ||
		built.result.AnalysisInputHash == "" {
		t.Fatal("review units", len(units))
	}
}

// observedReader calls after each page the Revision reader answered.
type observedReader struct {
	analyticsrevision.Reader
	after func(collection string, rows int)
}

func (o observedReader) Records(ctx context.Context, request analyticsrevision.PageRequest) (
	[]analyticsrevision.Record, error,
) {
	rows, err := o.Reader.Records(ctx, request)
	o.after("records", len(rows))
	return rows, err
}

func (o observedReader) SourceReferences(ctx context.Context, request analyticsrevision.PageRequest) (
	[]analyticsrevision.SourceReference, error,
) {
	rows, err := o.Reader.SourceReferences(ctx, request)
	o.after("references", len(rows))
	return rows, err
}

func (o observedReader) EngineInputs(ctx context.Context, request analyticsrevision.PageRequest) (
	[]analyticsrevision.EngineInput, error,
) {
	rows, err := o.Reader.EngineInputs(ctx, request)
	o.after("engine inputs", len(rows))
	return rows, err
}

// F1-A08: no read answers more than a page, and the file is written between two pages.
func TestAnalysisInputIsReadOnePageAtATime(t *testing.T) {
	r, revision := publishedForAnalysis(t)
	const size = 2
	var ledger bytes.Buffer
	pages := map[string][]int{}
	var written []int
	reader := observedReader{Reader: r.analysisReader(t), after: func(collection string, rows int) {
		pages[collection] = append(pages[collection], rows)
		if collection == "records" {
			written = append(written, ledger.Len())
		}
	}}

	if _, err := buildAnalysis(t, r.ctx, reader, size, analysisCommand(t, revision), &ledger); err != nil {
		t.Fatal(err)
	}

	records := r.count(t, `SELECT count(*) FROM trading_ledger_revision_records`)
	for collection, sizes := range pages {
		if slices.Max(sizes) > size {
			t.Fatal(collection, sizes)
		}
	}
	if len(pages["records"]) != records/size+1 || len(pages["references"]) != records/size+1 {
		t.Fatal(records, pages)
	}
	for i := 1; i < len(written); i++ {
		if written[i] <= written[i-1] {
			t.Fatal("no bytes written between pages", written)
		}
	}
	t.Log("pages", pages, "ledger bytes at each record page", written)

	direct, request := r.analysisReader(t), analyticsrevision.Request{
		OwnerID: strconv.FormatInt(owner, 10), RevisionID: revision,
	}
	for _, bad := range []analyticsrevision.PageRequest{
		{Request: request},
		{Request: request, Size: analyticsrevision.MaxPageSize + 1},
		{Request: analyticsrevision.Request{OwnerID: "0" + request.OwnerID, RevisionID: revision}, Size: 1},
		{Request: analyticsrevision.Request{OwnerID: request.OwnerID, RevisionID: "1"}, Size: 1},
	} {
		if _, err := direct.Records(r.ctx, bad); !errors.Is(err, analyticsrevision.ErrInvalidArgument) {
			t.Error(bad, err)
		}
	}
}

func (r resultRig) mustRefuseAnalysis(t *testing.T, reader analyticsrevision.Reader, command analyticsinput.Command,
	want error,
) {
	t.Helper()
	built, err := buildAnalysis(t, r.ctx, reader, 2, command, &bytes.Buffer{})
	if !errors.Is(err, want) || built.result.AnalysisInputHash != "" || built.result.InputIdentityJSON != nil {
		t.Errorf("got %v %q, want %v", err, built.result.AnalysisInputHash, want)
	}
}

// F1-A05: a V1 Revision has no analytics supplement and is not an input.
func TestAnalysisInputRefusesAV1Revision(t *testing.T) {
	r := newResultRig(t)
	r.mustReceive(t, true)
	r.mustRefuseAnalysis(t, r.analysisReader(t), analysisCommand(t, r.revisionOf(t, r.session)),
		analyticsinput.ErrUnsupported)
}

// invisible is every state that hides a Revision from its owner, and how to take it back.
func (r resultRig) invisible(t *testing.T) map[string][2]func() {
	t.Helper()
	var account int64
	if err := r.pool.QueryRow(r.ctx, `SELECT account_id FROM trading_books WHERE id=$1`, r.book).
		Scan(&account); err != nil {
		t.Fatal(err)
	}
	statement := func(sql string, args ...any) func() { return func() { r.exec(t, sql, args...) } }
	change := func(set, reset string) [2]func() { return [2]func(){statement(set), statement(reset)} }
	tombstone := func(kind string, id int64) [2]func() {
		return [2]func(){
			statement(`INSERT INTO trading_deleted_resources VALUES($1,$2,$3,1)`, owner, kind, id),
			statement(`DELETE FROM trading_deleted_resources WHERE target_type=$1`, kind),
		}
	}
	return map[string][2]func(){
		"account deletion pending": change(`UPDATE trading_accounts SET status='DELETION_PENDING'`,
			`UPDATE trading_accounts SET status='ACTIVE'`),
		"account archived": change(`UPDATE trading_accounts SET status='ARCHIVED'`,
			`UPDATE trading_accounts SET status='ACTIVE'`),
		"book deletion pending": change(`UPDATE trading_books SET status='DELETION_PENDING'`,
			`UPDATE trading_books SET status='ACTIVE'`),
		"book archived": change(`UPDATE trading_books SET status='ARCHIVED'`,
			`UPDATE trading_books SET status='ACTIVE'`),
		"session deletion pending": change(`UPDATE trading_import_sessions SET deletion_pending=true`,
			`UPDATE trading_import_sessions SET deletion_pending=false`),
		"session not accepted": change(`UPDATE trading_import_sessions SET status='PROCESSING_FAILED'`,
			`UPDATE trading_import_sessions SET status='ACCEPTED'`),
		"account tombstone": tombstone("TRADING_ACCOUNT", account),
		"book tombstone":    tombstone("TRADING_BOOK", r.book),
		"session tombstone": tombstone("TRADING_IMPORT_SESSION", r.session),
	}
}

// F1-A05: another owner and a deleted or inactive parent see no Revision, also when that happens while the
// pages are read or after the last one.
func TestAnalysisInputRefusesAnInvisibleRevision(t *testing.T) {
	r, revision := publishedForAnalysis(t)
	reader, command := r.analysisReader(t), analysisCommand(t, revision)

	other := command
	other.OwnerID = "1"
	r.mustRefuseAnalysis(t, reader, other, analyticsinput.ErrNotFound)
	unknown := command
	unknown.RevisionID = "00000000-0000-4000-8000-000000000000"
	r.mustRefuseAnalysis(t, reader, unknown, analyticsinput.ErrNotFound)

	for name, state := range r.invisible(t) {
		set, reset := state[0], state[1]
		for _, moment := range []string{"before", "after the first record page", "after the last page"} {
			t.Run(name+" "+moment, func(t *testing.T) {
				done := false
				once := func(now bool) {
					if now && !done {
						done = true
						set()
					}
				}
				once(moment == "before")
				r.mustRefuseAnalysis(t, observedReader{Reader: reader, after: func(collection string, rows int) {
					once(moment == "after the first record page" && collection == "records")
					// The references are the last collection and their last page is the short one.
					once(moment == "after the last page" && collection == "references" && rows < 2)
				}}, command, analyticsinput.ErrNotFound)
				if !done {
					t.Error("the state was never applied")
				}
				reset()
			})
		}
	}

	if _, err := buildAnalysis(t, r.ctx, reader, 2, command, &bytes.Buffer{}); err != nil {
		t.Fatal("after every state was taken back:", err)
	}
}

// F1-A05: published rows that no longer agree with the hashes and counts of their Revision give no result.
func TestAnalysisInputRefusesADamagedRevision(t *testing.T) {
	r, revision := publishedForAnalysis(t)
	reader, command := r.analysisReader(t), analysisCommand(t, revision)
	// Publication forbids these changes, so the damage is made with its triggers off.
	for _, table := range []string{"trading_records", "trading_ledger_revisions",
		"trading_ledger_analytics_supplement"} {
		if _, err := r.pool.Exec(r.ctx, `ALTER TABLE `+table+` DISABLE TRIGGER USER`); err != nil {
			t.Fatal(err)
		}
	}
	r.exec(t, `CREATE TABLE kept_supplement AS SELECT * FROM trading_ledger_analytics_supplement`)
	const oneRecord = ` WHERE record_id=(SELECT max(record_id COLLATE "C") FROM trading_records)`

	for name, damage := range map[string][2]string{
		"record": {
			`UPDATE trading_records SET record_json=record_json||'{"damaged":true}'` + oneRecord,
			`UPDATE trading_records SET record_json=record_json-'damaged'`,
		},
		"manifest": {
			`UPDATE trading_ledger_revisions SET reconciliation_manifest_json=reconciliation_manifest_json||
  '{"damaged":true}'`,
			`UPDATE trading_ledger_revisions SET reconciliation_manifest_json=reconciliation_manifest_json-'damaged'`,
		},
		"supplement row": {
			`UPDATE trading_ledger_analytics_supplement SET engine_input_json=engine_input_json||'{"damaged":true}'`,
			`UPDATE trading_ledger_analytics_supplement SET engine_input_json=engine_input_json-'damaged'`,
		},
		"supplement row missing": {
			`DELETE FROM trading_ledger_analytics_supplement`,
			`INSERT INTO trading_ledger_analytics_supplement SELECT * FROM kept_supplement`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r.exec(t, damage[0])
			r.mustRefuseAnalysis(t, reader, command, analyticsinput.ErrIntegrity)
			r.exec(t, damage[1])
			if _, err := buildAnalysis(t, r.ctx, reader, 2, command, &bytes.Buffer{}); err != nil {
				t.Fatal("after the damage was repaired:", err)
			}
		})
	}
}
