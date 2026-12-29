package importcreate_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	stdmaps "maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The ADR-103 reads of published Revisions, on Revisions that the production receiver published.

const (
	ledgerAudience  = "refinvest:trading-review:ledger:v1"
	ledgerGetScope  = "trading-review:ledger:revision:read"
	ledgerListScope = "trading-review:ledger:revisions:list"
	ledgerGetPath   = "/internal/trading-review/v1/ledger-revisions/"
)

type ledgerRig struct {
	resultRig
	second int64
	// sent holds the document of each Session as Compute sent it.
	sent map[int64]object
	get  ledgerrevision.Get
	list ledgerrevision.List
}

// newLedgerRig publishes the two overlapping Sessions of one Book as V1 or V2.
func newLedgerRig(t *testing.T, pin normalizationrun.ResultPin, path string) ledgerRig {
	t.Helper()
	r := ledgerRig{resultRig: newResultRigAdmitting(t, pin), sent: map[int64]object{}}
	r.serve(t, documentOf(t, path, "first"), r.compute.requests()[0], r.current(t).job)
	r.sent[r.session] = r.results.document
	r.mustReceive(t, true)
	r.second = r.addSession(t, r.book, 2, documentOf(t, path, "overlapping"))
	r.sent[r.second] = r.results.document
	r.mustReceive(t, true)
	r.mustBeAccepted(t, r.session, r.second)
	r.pinTerms(t)
	r.get, r.list = ledgerReads(t, r.pool)
	return r
}

// pinTerms gives the fixture Runs the terms of the instruments that their documents trade, and one more.
func (r ledgerRig) pinTerms(t *testing.T) {
	t.Helper()
	r.ddl(t, `UPDATE trading_normalization_runs SET instrument_terms_json=(
 SELECT jsonb_agg(jsonb_build_object('instrumentId',i,'venueSymbol','SYMBOL '||i,'settlementAsset','USDT','quantityStep','0.001',
  'priceTick','0.1','contractMultiplier','1.50','settlementPrecision',8,'instrumentTermsVersion','terms of '||i))
 FROM (SELECT DISTINCT record_json->>'instrumentId' AS i FROM trading_records UNION SELECT 'never traded') named)`)
}

func ledgerReads(t *testing.T, pool *pgxpool.Pool) (ledgerrevision.Get, ledgerrevision.List) {
	t.Helper()
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("ledger read cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	get, list, err := ledgerread.New(pool, runner)
	if err != nil {
		t.Fatal(err)
	}
	return get, list
}

func (r ledgerRig) ofBook(page int64, size int32) ledgerrevision.ListQuery {
	return ledgerrevision.ListQuery{OwnerID: request().OwnerID, BookID: strconv.FormatInt(r.book, 10), Page: page, Size: size}
}

func (r ledgerRig) mustRead(t *testing.T, session int64) ledgerrevision.Revision {
	t.Helper()
	revision, err := r.get(r.ctx, ledgerrevision.Query{OwnerID: request().OwnerID, RevisionID: r.revisionOf(t, session)})
	if err != nil {
		t.Fatal(err)
	}
	return revision
}

type ledgerHTTP struct {
	*importHTTPIdentity
	server *httptest.Server
}

func ledgerServer(t *testing.T, pool *pgxpool.Pool, limit int, change func(*tradingrecord.OwnerQueryAdmissionOptions)) ledgerHTTP {
	t.Helper()
	identity := newImportHTTPIdentity(t)
	options := identity.options
	options.Callers[0].CreateImportAllowed = false
	options.Callers[0].GetLedgerRevisionAllowed, options.Callers[0].ListLedgerRevisionsAllowed = true, true
	if change != nil {
		change(&options)
	}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("ledger cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewOwnerRuntimeHTTP(runner, options, nil, nil,
		tradingrecord.OwnerListSelection{LedgerRevision: true, LedgerRevisionsResponseBytes: limit},
		nil, nil, false, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return ledgerHTTP{identity, server}
}

func (s ledgerHTTP) request(t *testing.T, path, token string, body io.Reader) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, s.server.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Traceparent", importTrace)
	r.Header.Set("X-Owner-ID", foreignMember)
	return r
}

func (s ledgerHTTP) read(t *testing.T, path, token string, status int, code string) map[string]any {
	t.Helper()
	return sessionResponseAt(t, s.server.Client(), s.request(t, path, token, nil), status, code)
}

// shown is a successful body with every number as it was written, checked against the public schema when that
// check is on.
func (s ledgerHTTP) shown(t *testing.T, path, scope string) map[string]any {
	t.Helper()
	response, err := s.server.Client().Do(s.request(t, path, s.sign(ledgerAudience, scope), nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s = %d %.300s %v", path, response.StatusCode, raw, err)
	}
	mustFitPublicSchema(t, resultRead{name: path, scope: scope}, raw)
	return exactObject(t, raw)
}

func ledgerListPath(book int64) string {
	return "/internal/trading-review/v1/books/" + strconv.FormatInt(book, 10) + "/ledger-revisions"
}

// expectedRevision comes from the document that Compute sent and the stored Run, not from the Revision row,
// except for the values that the publication itself chose.
func (r ledgerRig) expectedRevision(t *testing.T, session int64, completeness, start, end string) map[string]any {
	t.Helper()
	var id, identity, terms, published, policy string
	var number int64
	if err := r.pool.QueryRow(r.ctx, `
SELECT v.id::text,v.revision_number,n.input_identity_json::text,n.instrument_terms_json::text,
  to_char(v.published_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US'),s.data_policy_version
FROM trading_import_sessions s JOIN trading_ledger_revisions v ON v.import_session_id=s.id
JOIN trading_normalization_runs n ON n.id=v.run_id WHERE s.id=$1`, session).
		Scan(&id, &number, &identity, &terms, &published, &policy); err != nil {
		t.Fatal(err)
	}
	published = strings.TrimRight(strings.TrimRight(published, "0"), ".") + "Z"
	input := exactObject(t, []byte(identity))
	document := r.sent[session]
	manifest := document["reconciliationManifest"].(object)

	var pinned []map[string]any
	if err := json.Unmarshal([]byte(terms), &pinned); err != nil {
		t.Fatal(err)
	}
	traded := map[string]bool{}
	for _, record := range items(document["canonicalRecords"]) {
		traded[record["instrumentId"].(string)] = true
	}
	descriptors := []any{}
	for _, name := range slices.Sorted(stdmaps.Keys(traded)) {
		index := slices.IndexFunc(pinned, func(term map[string]any) bool { return term["instrumentId"] == name })
		descriptors = append(descriptors, map[string]any{
			"instrumentId": name, "venue": "BINANCE", "venueSymbol": pinned[index]["venueSymbol"],
			"productFamily": "LINEAR_PERPETUAL", "settlementAsset": "USDT", "contractMultiplier": "1.50",
			"instrumentTermsVersion": pinned[index]["instrumentTermsVersion"],
		})
	}

	artifacts := []any{}
	for _, role := range []string{"TRADE_HISTORY", "POSITION_HISTORY"} {
		artifact := input["artifactsByRole"].(map[string]any)[role].(map[string]any)
		artifacts = append(artifacts, map[string]any{"artifactId": artifact["artifactId"], "role": role, "sha256": artifact["sha256"]})
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	sent := exactObject(t, encoded)
	quality, versions := sent["qualityReport"].(map[string]any), input["targetVersionSet"].(map[string]any)
	capability := sent["capability"].([]any)
	slices.SortFunc(capability, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	quality["capability"] = capability
	canonical, err := canonicaljson.Decode(identity)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := canonicaljson.Hash(canonical)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"id": id, "tradingBookId": strconv.FormatInt(r.book, 10), "revisionNumber": json.Number(strconv.FormatInt(number, 10)),
		"inputSetHash": hash, "hashSpecificationVersion": "TRADING_INPUT_SET_HASH_V1",
		"sourceArtifacts": artifacts, "sourceTimezone": input["sourceTimezone"], "reviewTimezone": input["reviewTimezone"],
		"declaredPositionMode": "ONE_WAY",
		"productDeclaration": map[string]any{"venue": "BINANCE", "productFamily": "LINEAR_PERPETUAL",
			"positionMode": "ONE_WAY", "settlementAsset": "USDT"},
		"contentHash": document["ledgerContentHash"], "sourceImportSessionIds": []any{strconv.FormatInt(session, 10)},
		"coverage":              map[string]any{"startInclusive": start, "endExclusive": end},
		"coverageCompleteness":  completeness,
		"canonicalRecordCount":  json.Number(strconv.Itoa(len(items(document["canonicalRecords"])))),
		"episodeCount":          json.Number(strconv.Itoa(len(items(manifest["reviewUnits"])))),
		"instrumentDescriptors": descriptors, "normalizerVersionSet": versions["normalizer"],
		"reconstructionVersionSet": versions["reconstruction"], "dataPolicyVersion": policy,
		"reconciliationManifestHash": manifest["manifestHash"], "capability": capability, "qualitySummary": quality,
		"parentLedgerRevisionIds": []any{}, "lineage": nil, "createdAt": published, "publishedAt": published,
	}
}

func TestLedgerRevisionReadsShowWhatWasPublished(t *testing.T) {
	for name, tc := range map[string]struct {
		pin  normalizationrun.ResultPin
		path string
	}{
		"V1": {normalizationrun.ResultPinV1, "testdata/overlapping-import-v1.json"},
		"V2": {normalizationrun.ResultPinV2, overlapV2Path},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLedgerRig(t, tc.pin, tc.path)
			s := ledgerServer(t, r.pool, 1<<20, nil)
			first := r.expectedRevision(t, r.session, "COMPLETE", "2026-01-02T10:00:01Z", "2026-01-02T10:05:02Z")
			second := r.expectedRevision(t, r.second, "COMPLETE", "2026-01-02T10:00:01Z", "2026-01-03T10:05:02Z")
			for _, want := range []map[string]any{first, second} {
				if got := s.shown(t, ledgerGetPath+want["id"].(string), ledgerGetScope); !reflect.DeepEqual(got, want) {
					t.Fatalf("got  %v\nwant %v", got, want)
				}
			}
			if len(second["instrumentDescriptors"].([]any)) != 1 || first["episodeCount"] != json.Number("1") ||
				second["episodeCount"] != json.Number("2") || first["revisionNumber"] != json.Number("1") {
				t.Fatal("fixture", first, second)
			}

			for query, c := range map[string]struct {
				page, size int
				items      []any
			}{
				"": {0, 20, []any{second, first}}, "?size=1": {0, 1, []any{second}}, "?size=1&page=1": {1, 1, []any{first}},
				"?page=1": {1, 20, []any{}}, "?page=2147483647&size=100": {2147483647, 100, []any{}},
			} {
				want := map[string]any{"items": c.items, "page": json.Number(strconv.Itoa(c.page)),
					"size": json.Number(strconv.Itoa(c.size)), "total": json.Number("2")}
				if got := s.shown(t, ledgerListPath(r.book)+query, ledgerListScope); !reflect.DeepEqual(got, want) {
					t.Fatalf("%q = %v", query, got)
				}
			}
		})
	}
}

// Each change is one a deletion or another Member makes. The first Session's Revision is the one that is read.
func TestLedgerRevisionReadsFollowOwnerAndDeletion(t *testing.T) {
	r := newLedgerRig(t, normalizationrun.ResultPinV2, overlapV2Path)
	// A deletion record of the fixture names no request.
	r.ddl(t, `ALTER TABLE trading_deleted_resources DROP CONSTRAINT IF EXISTS trading_deleted_resources_deletion_request_id_fkey`)
	id := r.revisionOf(t, r.session)
	session, book, owner := strconv.FormatInt(r.session, 10), strconv.FormatInt(r.book, 10), request().OwnerID
	deleted := func(kind, target string) string {
		return `INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id) VALUES(` +
			owner + `,'` + kind + `',` + target + `,1)`
	}
	restore := `DELETE FROM trading_deleted_resources`
	account := `(SELECT account_id FROM trading_books WHERE id=` + book + `)`

	for _, tc := range []struct {
		name, apply, revert string
		get, list           error
		total               int64
	}{
		{"current", `SELECT 1`, `SELECT 1`, nil, nil, 2},
		{"raw files deleted", `UPDATE trading_source_artifacts SET retention_status='DELETED',deleted_at=now(),object_key=NULL,wrapped_dek=NULL,key_version=NULL`,
			`SELECT 1`, nil, nil, 2},
		{"raw files expired", `UPDATE trading_source_artifacts SET raw_expires_at=now()-interval '1 day'`, `SELECT 1`, nil, nil, 2},
		{"Session deletion accepted", `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=` + session,
			`UPDATE trading_import_sessions SET deletion_pending=false`, ledgerrevision.ErrDeleted, nil, 1},
		{"Session deletion recorded", deleted("TRADING_IMPORT_SESSION", session), restore, ledgerrevision.ErrDeleted, nil, 1},
		{"Book deletion recorded", deleted("TRADING_BOOK", book), restore, ledgerrevision.ErrDeleted, ledgerrevision.ErrDeleted, 0},
		{"Account deletion recorded", deleted("TRADING_ACCOUNT", account), restore, ledgerrevision.ErrDeleted, ledgerrevision.ErrDeleted, 0},
		{"Book archived", `UPDATE trading_books SET status='ARCHIVED' WHERE id=` + book,
			`UPDATE trading_books SET status='ACTIVE' WHERE id=` + book, ledgerrevision.ErrDeleted, ledgerrevision.ErrDeleted, 0},
		{"Account archived", `UPDATE trading_accounts SET status='ARCHIVED' WHERE id=` + account,
			`UPDATE trading_accounts SET status='ACTIVE' WHERE id=` + account, ledgerrevision.ErrDeleted, ledgerrevision.ErrDeleted, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r.ddl(t, tc.apply)
			defer r.ddl(t, tc.revert)
			revision, err := r.get(r.ctx, ledgerrevision.Query{OwnerID: owner, RevisionID: id})
			if !errors.Is(err, tc.get) || tc.get == nil && revision.ID != id {
				t.Error("single", err)
			}
			page, err := r.list(r.ctx, r.ofBook(0, 20))
			if !errors.Is(err, tc.list) || page.Total != tc.total || int64(len(page.Items)) != tc.total {
				t.Error("list", err, page.Total, len(page.Items))
			}
			// Another Member learns nothing from the state of the resource.
			_, err = r.get(r.ctx, ledgerrevision.Query{OwnerID: foreignMember, RevisionID: id})
			other := r.ofBook(0, 20)
			other.OwnerID = foreignMember
			_, listErr := r.list(r.ctx, other)
			if !errors.Is(err, ledgerrevision.ErrNotFound) || !errors.Is(listErr, ledgerrevision.ErrNotFound) {
				t.Error("another Member", err, listErr)
			}
		})
	}

	unknown := r.ofBook(0, 20)
	unknown.BookID = "77"
	if _, err := r.list(r.ctx, unknown); !errors.Is(err, ledgerrevision.ErrNotFound) {
		t.Error("unknown Book", err)
	}
	if _, err := r.get(r.ctx, ledgerrevision.Query{OwnerID: owner, RevisionID: "00000000-0000-4000-8000-000000000000"}); !errors.Is(err, ledgerrevision.ErrNotFound) {
		t.Error("unknown Revision", err)
	}
	r.ddl(t, deleted("TRADING_BOOK", "77"))
	if _, err := r.list(r.ctx, unknown); !errors.Is(err, ledgerrevision.ErrDeleted) {
		t.Error("a Book whose rows are gone", err)
	}
}

// A Revision that lacks a needed value refuses the single read and the whole page. The other Revision stays
// readable on its own.
func TestLedgerRevisionThatCannotBeBuiltIsAnError(t *testing.T) {
	r := newLedgerRig(t, normalizationrun.ResultPinV2, overlapV2Path)
	r.ddl(t, `DROP TRIGGER revision_no_update ON trading_ledger_revisions; DROP TRIGGER record_no_update ON trading_records;
ALTER TABLE trading_ledger_allocations DROP CONSTRAINT trading_ledger_allocations_revision_id_record_id_fkey`)
	id, other := r.revisionOf(t, r.session), r.revisionOf(t, r.second)
	revision := func(change string) string {
		return `UPDATE trading_ledger_revisions SET ` + change + ` WHERE id='` + id + `'`
	}
	unit := func(status string) string {
		return `UPDATE trading_ledger_review_units SET unit_json=jsonb_set(unit_json,'{reconstructionStatus}','` + status + `') WHERE revision_id='` + id + `'`
	}
	for name, tc := range map[string]struct {
		change string
		want   error
	}{
		"nothing observed":          {revision(`coverage_json=(SELECT jsonb_agg(c||'{"earliestObservedAt":null,"latestObservedAt":null}') FROM jsonb_array_elements(coverage_json) c)`), ledgerrevision.ErrIntegrity},
		"half an observation":       {revision(`coverage_json=jsonb_set(coverage_json,'{0,latestObservedAt}','null')`), ledgerrevision.ErrIntegrity},
		"one source file only":      {revision(`coverage_json=coverage_json-0`), ledgerrevision.ErrIntegrity},
		"instrument without terms":  {`UPDATE trading_normalization_runs SET instrument_terms_json='[]' WHERE import_session_id=` + strconv.FormatInt(r.session, 10), ledgerrevision.ErrIntegrity},
		"incomplete terms":          {`UPDATE trading_normalization_runs SET instrument_terms_json=(SELECT jsonb_agg(e-'venueSymbol') FROM jsonb_array_elements(instrument_terms_json) e) WHERE import_session_id=` + strconv.FormatInt(r.session, 10), ledgerrevision.ErrIntegrity},
		"missing record":            {`DELETE FROM trading_ledger_revision_records WHERE ctid=(SELECT ctid FROM trading_ledger_revision_records WHERE revision_id='` + id + `' LIMIT 1)`, ledgerrevision.ErrIntegrity},
		"missing unit":              {revision(`counts_json=jsonb_set(counts_json,'{reviewUnitCount}','2')`), ledgerrevision.ErrIntegrity},
		"no counts":                 {revision(`counts_json='{}'`), ledgerrevision.ErrIntegrity},
		"unknown unit status":       {unit(`"BOTH_CENSORED"`), ledgerrevision.ErrIntegrity},
		"no unit status":            {unit(`null`), ledgerrevision.ErrIntegrity},
		"identity of another Book":  {revision(`input_identity_json=jsonb_set(input_identity_json,'{tradingBookId}','"1"')`), ledgerrevision.ErrIntegrity},
		"identity of other Session": {revision(`input_identity_json=jsonb_set(input_identity_json,'{sourceImportSessionIds}','["1"]')`), ledgerrevision.ErrIntegrity},
		"identity without a file":   {revision(`input_identity_json=input_identity_json#-'{artifactsByRole,TRADE_HISTORY}'`), ledgerrevision.ErrIntegrity},
		"another hash version":      {revision(`input_hash_specification_version='V2'`), ledgerrevision.ErrIntegrity},
		"additional version":        {revision(`target_version_set_json=jsonb_set(target_version_set_json,'{normalizer,extra}','"x"')`), ledgerrevision.ErrIntegrity},
		"missing version":           {revision(`target_version_set_json=target_version_set_json#-'{reconstruction,reconciliationVersion}'`), ledgerrevision.ErrIntegrity},
		"broken quality":            {revision(`quality_report_json=quality_report_json-'validationIssues'`), ledgerrevision.ErrIntegrity},
		"broken capability":         {revision(`capability_json='[null]'`), ledgerrevision.ErrIntegrity},
		"Session not accepted":      {`UPDATE trading_import_sessions SET status='VALIDATING' WHERE id=` + strconv.FormatInt(r.session, 10), ledgerrevision.ErrIntegrity},
		"quality over the limit": {revision(`quality_report_json=jsonb_set(quality_report_json,'{validationIssues}',
 (SELECT jsonb_agg('{"code":"X","severity":"ERROR","artifactRole":"TRADE_HISTORY"}'::jsonb) FROM generate_series(1,20000)))`), ledgerrevision.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := r.pool.Begin(r.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(r.ctx)
			// The reads use another connection, so the change is committed and taken back from a copy of the tables.
			backup := `CREATE TABLE b_v AS TABLE trading_ledger_revisions; CREATE TABLE b_n AS SELECT id,instrument_terms_json FROM trading_normalization_runs;
CREATE TABLE b_m AS TABLE trading_ledger_revision_records; CREATE TABLE b_u AS TABLE trading_ledger_review_units;`
			if _, err := tx.Exec(r.ctx, backup+tc.change); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(r.ctx); err != nil {
				t.Fatal(err)
			}
			defer r.ddl(t, `UPDATE trading_ledger_revisions v SET coverage_json=b.coverage_json,counts_json=b.counts_json,
 input_identity_json=b.input_identity_json,input_hash_specification_version=b.input_hash_specification_version,
 target_version_set_json=b.target_version_set_json,quality_report_json=b.quality_report_json,capability_json=b.capability_json
 FROM b_v b WHERE b.id=v.id;
UPDATE trading_normalization_runs n SET instrument_terms_json=b.instrument_terms_json FROM b_n b WHERE b.id=n.id;
INSERT INTO trading_ledger_revision_records SELECT * FROM b_m ON CONFLICT DO NOTHING;
UPDATE trading_ledger_review_units u SET unit_json=b.unit_json FROM b_u b WHERE (b.revision_id,b.review_unit_id)=(u.revision_id,u.review_unit_id);
UPDATE trading_import_sessions SET status='ACCEPTED'; DROP TABLE b_v,b_n,b_m,b_u`)

			if _, err := r.get(r.ctx, ledgerrevision.Query{OwnerID: request().OwnerID, RevisionID: id}); !errors.Is(err, tc.want) {
				t.Error("single", err)
			}
			if page, err := r.list(r.ctx, r.ofBook(0, 20)); !errors.Is(err, tc.want) || len(page.Items) != 0 {
				t.Error("list", err, len(page.Items))
			}
			if got, err := r.get(r.ctx, ledgerrevision.Query{OwnerID: request().OwnerID, RevisionID: other}); err != nil || got.ID != other {
				t.Error("the other Revision", err)
			}
		})
	}
	r.mustRead(t, r.session)
}

func TestLedgerRevisionCompletenessComesFromTheStoredUnits(t *testing.T) {
	r := newLedgerRig(t, normalizationrun.ResultPinV1, "testdata/overlapping-import-v1.json")
	id := r.revisionOf(t, r.second)
	units := func(first, second string) string {
		return `UPDATE trading_ledger_review_units u SET unit_json=jsonb_set(unit_json,'{reconstructionStatus}',
 to_jsonb(CASE WHEN review_unit_id=(SELECT min(review_unit_id) FROM trading_ledger_review_units WHERE revision_id=u.revision_id)
 THEN '` + first + `' ELSE '` + second + `' END::text)) WHERE revision_id='` + id + `'`
	}
	for _, tc := range []struct{ first, second, want string }{
		{"COMPLETE", "LEFT_CENSORED", "LEFT_CENSORED"}, {"RIGHT_CENSORED", "COMPLETE", "RIGHT_CENSORED"},
		{"LEFT_CENSORED", "RIGHT_CENSORED", "BOTH_CENSORED"}, {"UNSUPPORTED", "LEFT_CENSORED", "INDETERMINATE"},
		{"COMPLETE", "INCONSISTENT", "INDETERMINATE"}, {"COMPLETE", "COMPLETE", "COMPLETE"},
	} {
		r.ddl(t, units(tc.first, tc.second))
		if got := r.mustRead(t, r.second); got.CoverageCompleteness != tc.want {
			t.Errorf("%s and %s = %s", tc.first, tc.second, got.CoverageCompleteness)
		}
	}

	r.ddl(t, `DROP TRIGGER revision_no_update ON trading_ledger_revisions; DELETE FROM trading_ledger_allocations;
DELETE FROM trading_ledger_review_units; UPDATE trading_ledger_revisions SET counts_json=jsonb_set(counts_json,'{reviewUnitCount}','0')`)
	if got := r.mustRead(t, r.second); got.CoverageCompleteness != "INDETERMINATE" || got.EpisodeCount != 0 {
		t.Error("a Revision without units", got.CoverageCompleteness, got.EpisodeCount)
	}
}

func TestLedgerRevisionReadsNeedReadCommitted(t *testing.T) {
	r := newLedgerRig(t, normalizationrun.ResultPinV2, overlapV2Path)
	runner, err := database.NewRunner(r.pool, database.Options{CleanupTimeout: time.Second, Isolation: pgx.RepeatableRead,
		ObserveCleanup: func(error) { t.Error("cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	get, list, err := ledgerread.New(r.pool, runner)
	if err != nil {
		t.Fatal(err)
	}
	_, getErr := get(r.ctx, ledgerrevision.Query{OwnerID: request().OwnerID, RevisionID: r.revisionOf(t, r.session)})
	_, listErr := list(r.ctx, r.ofBook(0, 20))
	if !errors.Is(getErr, ledgerrevision.ErrUnavailable) || !errors.Is(listErr, ledgerrevision.ErrUnavailable) {
		t.Fatal(getErr, listErr)
	}

	stopped, cancel := context.WithCancel(r.ctx)
	cancel()
	if _, err := r.list(stopped, r.ofBook(0, 20)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLedgerRevisionHTTPChecksAuthorityBeforeTheDatabase(t *testing.T) {
	r := newLedgerRig(t, normalizationrun.ResultPinV2, overlapV2Path)
	reads := 0
	config := r.pool.Config()
	config.MaxConns = 1
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "trading_ledger_revisions") {
			reads++
		}
	})
	pool, err := pgxpool.NewWithConfig(r.ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := ledgerServer(t, pool, 1<<20, nil)
	get, list := ledgerGetPath+r.revisionOf(t, r.session), ledgerListPath(r.book)
	getToken, listToken := s.sign(ledgerAudience, ledgerGetScope), s.sign(ledgerAudience, ledgerListScope)

	for path, tokens := range map[string][]string{
		get:  {listToken, s.sign(importAudience, importGetScope), s.sign(importAudience, ledgerGetScope), s.sign(ledgerAudience, "trading-review:ledger:read")},
		list: {getToken, s.sign(importAudience, importListScope), s.sign(importAudience, ledgerListScope), s.sign(ledgerAudience, importListScope)},
	} {
		for _, token := range tokens {
			s.read(t, path, token, 401, "USER_DELEGATION_INVALID")
		}
	}
	if s.calls.Load() != 0 {
		t.Fatal("a token of another operation reached the authority")
	}
	for path, token := range map[string]string{get: getToken, list: listToken} {
		s.wrongScope.Store(true)
		s.read(t, path, token, 503, "AUTHORITY_UNAVAILABLE")
		s.wrongScope.Store(false)
		s.denied.Store(true)
		s.read(t, path, token, 403, "MEMBER_ACCESS_DENIED")
		s.denied.Store(false)
		s.read(t, path+"?page=x", token, 400, "REQUEST_INVALID")
	}
	s.read(t, ledgerGetPath+"ABCDEF01-0000-4000-8000-000000000000", getToken, 400, "REQUEST_INVALID")
	if reads != 0 {
		t.Fatal("a refused request reached the database")
	}

	s.read(t, get, getToken, 200, "")
	s.read(t, list, listToken, 200, "")
	if reads != 2 {
		t.Fatal("each read is one statement", reads)
	}
	foreign := s.signFor(ledgerAudience, ledgerGetScope, foreignMember)
	s.read(t, get, foreign, 404, "RESOURCE_NOT_FOUND")
	s.read(t, list, s.signFor(ledgerAudience, ledgerListScope, foreignMember), 404, "RESOURCE_NOT_FOUND")

	s.read(t, list, listToken, 200, "")
	small := ledgerServer(t, r.pool, 1000, nil)
	small.read(t, list, small.sign(ledgerAudience, ledgerListScope), 503, "TRADING_REVIEW_UNAVAILABLE")
	small.read(t, list+"?page=1", small.sign(ledgerAudience, ledgerListScope), 200, "")

	r.ddl(t, `UPDATE trading_import_sessions SET deletion_pending=true`)
	s.read(t, get, getToken, 410, "RESOURCE_DELETED")
	if page := s.read(t, list, listToken, 200, ""); page["total"] != float64(0) || len(page["items"].([]any)) != 0 {
		t.Fatal(page)
	}

	denied := ledgerServer(t, r.pool, 1<<20, func(o *tradingrecord.OwnerQueryAdmissionOptions) {
		o.Callers[0].ListLedgerRevisionsAllowed = false
	})
	denied.read(t, list, denied.sign(ledgerAudience, ledgerListScope), 403, "CALLER_NOT_ALLOWED")
}
