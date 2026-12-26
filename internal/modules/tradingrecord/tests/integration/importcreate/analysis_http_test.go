package importcreate_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The three ADR-102 operations over TLS on the production composition.

const (
	analysisAudience   = "refinvest:trading-review:analysis:v1"
	analysisAdmitScope = "trading-review:analysis:admit"
	analysisGetScope   = "trading-review:analysis:run:read"
	analysisListScope  = "trading-review:analysis:runs:list"

	analysisRunPath = "/internal/trading-review/v1/analysis-runs/"
	foreignMember   = "9007199254740994"
)

type analysisHTTP struct {
	analysisRig
	identity *importHTTPIdentity
	server   *httptest.Server
}

func (a analysisRig) snapshotRunner(t *testing.T) *database.Runner {
	t.Helper()
	return snapshotRunnerOf(t, a.pool)
}

func snapshotRunnerOf(t *testing.T, pool *pgxpool.Pool) *database.Runner {
	t.Helper()
	runner, err := database.NewRunner(pool, database.Options{
		Isolation: pgx.RepeatableRead, CleanupTimeout: time.Second,
		ObserveCleanup: func(error) { t.Error("analysis query cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func (a analysisRig) serve(t *testing.T) analysisHTTP {
	t.Helper()
	a.installMigrations(t, "analysis/0006_run_list_index.sql")
	identity := newImportHTTPIdentity(t)
	caller := &identity.options.Callers[0]
	caller.CreateImportAllowed = false
	caller.AdmitAnalysisAllowed, caller.GetAnalysisRunAllowed, caller.ListAnalysisRunsAllowed = true, true, true
	caller.GetAnalysisReviewAllowed, caller.GetAnalysisMetricAllowed = true, true
	caller.ListAnalysisUnitsAllowed, caller.GetAnalysisUnitAllowed, caller.ListAnalysisPairsAllowed = true, true, true

	file := filepath.Join(t.TempDir(), "version-set.json")
	if err := os.WriteFile(file, approvedVersionSet(t), 0600); err != nil {
		t.Fatal(err)
	}
	handler, closeHandler, err := bootstrap.NewAnalysisHTTP(a.pool, a.runner, a.snapshotRunner(t), identity.options,
		config.AnalysisAdmission{VersionSetFile: file, TimezoneDatabaseVersion: "2025a", PreparationTimeout: analysisTimeout},
		func(context.Context) (int64, error) { return a.ids.Add(1), nil })
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); closeHandler() })
	return analysisHTTP{analysisRig: a, identity: identity, server: server}
}

func (s analysisHTTP) token(scope string) string { return s.identity.sign(analysisAudience, scope) }

func (s analysisHTTP) foreign(scope string) string {
	return s.identity.signFor(analysisAudience, scope, foreignMember)
}

func (s analysisHTTP) request(t *testing.T, method, path, token, body string) *http.Request {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r, err := http.NewRequest(method, s.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Traceparent", importTrace)
	r.Header.Set("X-Owner-ID", foreignMember)
	return r
}

// send checks what every response of the operations has. Whether a missing result can be asked for again depends on
// its Run, so the caller checks that.
func (s analysisHTTP) send(t *testing.T, r *http.Request, status int, code string) map[string]any {
	t.Helper()
	response, err := s.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var body map[string]any
	decodeErr := json.NewDecoder(response.Body).Decode(&body)
	if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" ||
		response.Header.Get("Content-Type") != "application/json" || decodeErr != nil {
		t.Fatalf("%s %s = %d %v, want %d %s", r.Method, r.URL.RequestURI(), response.StatusCode, body, status, code)
	}
	retryable := status >= 502 || code == "CONCURRENT_MODIFICATION"
	if status >= 400 && (len(body) != 4 || body["code"] != code || body["traceId"] != importTrace[3:35] ||
		body["retryable"] != retryable && code != "RESULT_NOT_AVAILABLE" || body["message"] == "") {
		t.Fatalf("%s %s error = %v, want %s", r.Method, r.URL.RequestURI(), body, code)
	}
	return body
}

func (s analysisHTTP) postRequest(t *testing.T, token, key, body string) *http.Request {
	t.Helper()
	r := s.request(t, http.MethodPost,
		"/internal/trading-review/v1/ledger-revisions/"+s.revision+"/analyses", token, body)
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("Content-Type", "application/json")
	return r
}

func (s analysisHTTP) post(t *testing.T, key, body string, status int, code string) map[string]any {
	t.Helper()
	return s.send(t, s.postRequest(t, s.token(analysisAdmitScope), key, body), status, code)
}

func (s analysisHTTP) get(t *testing.T, id string, status int, code string) map[string]any {
	t.Helper()
	return s.send(t, s.request(t, http.MethodGet, analysisRunPath+id, s.token(analysisGetScope), ""), status, code)
}

func (s analysisHTTP) listPath(suffix string) string {
	return "/internal/trading-review/v1/books/" + strconv.FormatInt(s.book, 10) + "/analysis-runs" + suffix
}

func (s analysisHTTP) list(t *testing.T, query string, status int, code string) map[string]any {
	t.Helper()
	return s.send(t, s.request(t, http.MethodGet, s.listPath(query), s.token(analysisListScope), ""), status, code)
}

func analysisBody(config string) string { return `{"analysisConfig":` + config + `}` }

func listedIDs(t *testing.T, page map[string]any) []string {
	t.Helper()
	items, ok := page["items"].([]any)
	if !ok || len(page) != 4 {
		t.Fatal("page shape", page)
	}
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	return ids
}

func TestAnalysisHTTPAdmitsAndReadsTheSameRun(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	body := analysisBody(analysisConfigJSON)

	// Each operation accepts only its own audience and scope, before the authority is asked.
	for _, token := range []string{
		s.token(analysisGetScope), s.token(analysisListScope), s.identity.sign(importAudience, importScope),
		s.identity.sign(importAudience, analysisAdmitScope),
	} {
		s.send(t, s.postRequest(t, token, "key", body), 401, "USER_DELEGATION_INVALID")
	}
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+"1", s.token(analysisListScope), ""), 401, "USER_DELEGATION_INVALID")
	s.send(t, s.request(t, http.MethodGet, s.listPath(""), s.token(analysisGetScope), ""), 401, "USER_DELEGATION_INVALID")
	unknown := s.postRequest(t, s.token(analysisAdmitScope), "key", body)
	unknown.Header.Set("Authorization", "Bearer "+strings.Repeat("C", 43))
	s.send(t, unknown, 401, "SERVICE_AUTHENTICATION_FAILED")
	if s.identity.calls.Load() != 0 {
		t.Fatal("a refused profile reached the authority")
	}

	s.identity.wrongScope.Store(true)
	s.post(t, "key", body, 503, "AUTHORITY_UNAVAILABLE")
	s.identity.wrongScope.Store(false)
	s.identity.denied.Store(true)
	s.post(t, "key", body, 403, "MEMBER_ACCESS_DENIED")
	s.get(t, "1", 403, "MEMBER_ACCESS_DENIED")
	s.list(t, "", 403, "MEMBER_ACCESS_DENIED")
	s.identity.denied.Store(false)

	s.post(t, "", body, 400, "IDEMPOTENCY_KEY_INVALID")
	s.post(t, "a key", body, 400, "IDEMPOTENCY_KEY_INVALID")
	for _, invalid := range []string{
		``, `[]`, `{}`, `{"analysisConfig":null}`, `{"analysisConfig":"x"}`,
		`{"analysisConfig":{},"analysisConfig":{}}`, `{"analysisConfig":{},"ownerId":"1"}`,
		`{"analysisConfig":{},"publishAsLatest":null}`, `{"analysisConfig":{},"publishAsLatest":1}`,
		`{"analysisConfig":{},"analyticsVersionSet":[]}`, `{"analysisConfig":{},"analyticsVersionSet":{}}`,
		body + `{}`, analysisBody(strings.Replace(analysisConfigJSON, "00:00:00Z", "00:00:00", 1)),
		analysisBody(`{"padding":"` + strings.Repeat("x", 16<<10) + `"}`),
	} {
		s.post(t, "key", invalid, 400, "REQUEST_INVALID")
	}
	untyped := s.postRequest(t, s.token(analysisAdmitScope), "key", body)
	untyped.Header.Set("Content-Type", "text/plain")
	s.send(t, untyped, 400, "REQUEST_INVALID")
	queried := s.postRequest(t, s.token(analysisAdmitScope), "key", body)
	queried.URL.RawQuery = "force=true"
	s.send(t, queried, 400, "REQUEST_INVALID")
	// ADR-102: a config of another shape is a malformed request and a value it cannot use is not.
	for _, change := range [][2]string{
		{`"reviewTimezone":"UTC",`, ``},
		{`"reviewTimezone":"UTC"`, `"reviewTimezone":"UTC","extra":true`},
		{`"reviewTimezone":"UTC"`, `"reviewTimezone":1`},
		{`"reviewTimezone":"UTC"`, `"reviewTimezone":null`},
		{`"schemaVersion":1`, `"schemaVersion":1.0`},
	} {
		changed := strings.Replace(analysisConfigJSON, change[0], change[1], 1)
		if changed == analysisConfigJSON {
			t.Fatal("the config has no", change[0])
		}
		s.post(t, "key", analysisBody(changed), 400, "REQUEST_INVALID")
	}
	s.post(t, "key", analysisBody(strings.Replace(analysisConfigJSON, `"2025a"`, `"2024a"`, 1)), 422, "INVALID_ANALYSIS_CONFIG")
	other := strings.Replace(string(approvedVersionSet(t)), "sha256:1111", "sha256:2222", 1)
	s.post(t, "key", `{"analysisConfig":`+analysisConfigJSON+`,"analyticsVersionSet":`+other+`}`, 422, "VERSION_UNAVAILABLE")
	s.mustStore(t, 0, 0)

	// A null version set is the omitted one.
	created := s.post(t, "key", `{"analysisConfig":`+analysisConfigJSON+`,"analyticsVersionSet":null,"publishAsLatest":false}`, 202, "")
	id, _ := created["id"].(string)
	members := []string{"analysisConfig", "analysisConfigHash", "analyticsVersionSet", "createdAt", "id",
		"ledgerRevisionId", "progressStage", "qualityStatus", "status", "tradingBookId", "updatedAt"}
	if got := keysOf(created); !slices.Equal(got, members) {
		t.Fatal("TradingAnalysisRun members", got)
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil || created["tradingBookId"] != strconv.FormatInt(s.book, 10) ||
		created["ledgerRevisionId"] != s.revision || created["status"] != "PENDING" ||
		created["progressStage"] != "QUEUED" || created["analysisConfigHash"] != analysisConfigHash {
		t.Fatal("admitted Run", created)
	}
	s.mustStore(t, 1, 1)

	approved := `{"analysisConfig":` + analysisConfigJSON + `,"analyticsVersionSet":` + string(approvedVersionSet(t)) +
		`,"publishAsLatest":false}`
	if replay := s.post(t, "key", approved, 202, ""); !reflect.DeepEqual(replay, created) {
		t.Fatal("replay differs", replay)
	}
	s.post(t, "key", body, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT")
	// The same execution asked with another publication choice does not join the Run.
	s.post(t, "second", body, 409, "RESOURCE_STATE_CONFLICT")
	if reused := s.post(t, "second", approved, 202, ""); !reflect.DeepEqual(reused, created) {
		t.Fatal("the same execution made another Run", reused)
	}
	s.mustStore(t, 1, 2)

	// The queries project the stored Run exactly as admission did.
	if read := s.get(t, id, 200, ""); !reflect.DeepEqual(read, created) {
		t.Fatal("GET differs from POST", read, created)
	}
	page := s.list(t, "", 200, "")
	if page["page"] != 0.0 || page["size"] != 20.0 || page["total"] != 1.0 ||
		!reflect.DeepEqual(page["items"], []any{created}) {
		t.Fatal("list", page)
	}

	s.get(t, "1", 404, "RESOURCE_NOT_FOUND")
	s.get(t, "0"+id, 404, "RESOURCE_NOT_FOUND")
	s.get(t, "not-a-run", 404, "RESOURCE_NOT_FOUND")
	for _, invalid := range []string{id + "?owner=1", id + "?", "%31"} {
		s.get(t, invalid, 400, "REQUEST_INVALID")
	}
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+id, s.token(analysisGetScope), "{}"), 400, "REQUEST_INVALID")
	for _, invalid := range []string{"?", "?page=-1", "?size=0", "?size=101", "?page=1&page=1", "?sort=id", "?page=01"} {
		s.list(t, invalid, 400, "REQUEST_INVALID")
	}
	s.send(t, s.request(t, http.MethodGet, "/internal/trading-review/v1/books/0"+strconv.FormatInt(s.book, 10)+"/analysis-runs",
		s.token(analysisListScope), ""), 400, "REQUEST_INVALID")
	s.send(t, s.request(t, http.MethodGet, "/internal/trading-review/v1/books/1/analysis-runs",
		s.token(analysisListScope), ""), 404, "RESOURCE_NOT_FOUND")

	s.send(t, s.request(t, http.MethodGet, analysisRunPath+id, s.foreign(analysisGetScope), ""), 404, "RESOURCE_NOT_FOUND")
	s.send(t, s.request(t, http.MethodGet, s.listPath(""), s.foreign(analysisListScope), ""), 404, "RESOURCE_NOT_FOUND")
	s.send(t, s.postRequest(t, s.foreign(analysisAdmitScope), "foreign", body), 404, "RESOURCE_NOT_FOUND")

	// An unserved method is not an operation.
	for _, r := range []*http.Request{
		s.request(t, http.MethodDelete, analysisRunPath+id, s.token(analysisGetScope), ""),
		s.request(t, http.MethodPost, s.listPath(""), s.token(analysisListScope), ""),
		s.request(t, http.MethodGet, analysisRunPath+id+"/result", s.token(analysisGetScope), ""),
	} {
		response, err := s.server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 404 || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("unserved route", r.Method, r.URL.Path, response.StatusCode)
		}
	}

	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	s.finish(t, number, "FAILED")
	failed := s.get(t, id, 200, "")
	want := map[string]any{"code": "RETRY_EXHAUSTED", "message": "분석을 완료하지 못했습니다.", "retryable": false}
	if failed["status"] != "FAILED" || failed["progressStage"] != "TERMINAL" || failed["completedAt"] != created["createdAt"] ||
		!reflect.DeepEqual(failed["failure"], want) || len(failed) != len(members)+2 {
		t.Fatal("failed Run", failed)
	}

	// A code outside the public enum, and a COMPLETED Run that has no result, are not sent.
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	s.exec(t, `UPDATE trading_analysis_runs SET failure_code='PRIVATE_DETAIL'`)
	s.get(t, id, 500, "INTERNAL_ERROR")
	s.list(t, "", 500, "INTERNAL_ERROR")
	s.finish(t, number, "COMPLETED")
	s.get(t, id, 500, "INTERNAL_ERROR")
	s.list(t, "", 500, "INTERNAL_ERROR")

	s.ddl(t, `ALTER TABLE trading_analysis_runs RENAME TO trading_analysis_runs_moved`)
	s.get(t, id, 503, "TRADING_REVIEW_UNAVAILABLE")
	s.list(t, "", 503, "TRADING_REVIEW_UNAVAILABLE")
}

func keysOf(value map[string]any) []string {
	keys := []string{}
	for key := range value {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// threeRuns admits three executions that differ in their period.
func (a analysisRig) threeRuns(t *testing.T) []contract.Run {
	t.Helper()
	runs := []contract.Run{}
	for _, day := range []string{"02", "03", "04"} {
		cmd := a.command("run-" + day)
		cmd.AnalysisConfig = replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"2025-02-`+day+`T00:00:00Z"`)
		runs = append(runs, a.mustAdmit(t, cmd))
	}
	return runs
}

func TestAnalysisHTTPListsNewestFirstFromTheCurrentAccess(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	runs := s.threeRuns(t)
	ids := []string{}
	for _, run := range runs {
		ids = append(ids, strconv.FormatInt(run.ID, 10))
	}
	// The first is the oldest; the other two share a time and order by ID.
	s.exec(t, `UPDATE trading_analysis_runs SET created_at=created_at+interval '1 hour',
updated_at=updated_at+interval '1 hour' WHERE id<>$1`, runs[0].ID)
	s.exec(t, `UPDATE trading_analysis_runs SET created_at=(SELECT created_at FROM trading_analysis_runs WHERE id=$1)
WHERE id=$2`, runs[1].ID, runs[2].ID)

	check := func(query string, total float64, want ...string) {
		t.Helper()
		page := s.list(t, query, 200, "")
		if got := listedIDs(t, page); page["total"] != total || !slices.Equal(got, append([]string{}, want...)) {
			t.Fatal(query, page["total"], got, "want", total, want)
		}
	}
	check("", 3, ids[1], ids[2], ids[0])
	check("?size=2", 3, ids[1], ids[2])
	check("?page=1&size=2", 3, ids[0])
	check("?page=2147483647&size=100", 3)

	// Deleting only the raw files of the Session hides nothing. The rows are what that deletion leaves.
	s.exec(t, `INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
SELECT $1,'TRADING_SOURCE_ARTIFACT',id,1 FROM trading_source_artifacts WHERE import_session_id=$2`, owner, s.session)
	s.exec(t, `UPDATE trading_import_sessions SET deletion_generation=deletion_generation+1 WHERE id=$1`, s.session)
	check("", 3, ids[1], ids[2], ids[0])
	s.get(t, ids[0], 200, "")

	// A Run over a deleted Revision is in neither the items nor the total.
	s.exec(t, `INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
VALUES($1,'TRADING_IMPORT_SESSION',$2,2)`, owner, int64(4242))
	s.exec(t, `UPDATE trading_analysis_runs SET import_session_id=4242 WHERE id=$1`, runs[2].ID)
	check("", 2, ids[1], ids[0])
	check("?page=1&size=1", 2, ids[0])
	s.get(t, ids[2], 410, "RESOURCE_DELETED")
	s.get(t, ids[1], 200, "")

	s.exec(t, `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=$1`, s.session)
	check("", 0)
	s.get(t, ids[0], 410, "RESOURCE_DELETED")
	s.send(t, s.request(t, http.MethodGet, analysisRunPath+ids[0], s.foreign(analysisGetScope), ""), 404, "RESOURCE_NOT_FOUND")
}

func TestAnalysisHTTPAnswersGoneAfterAParentDeletion(t *testing.T) {
	for _, name := range []string{"Book", "Account"} {
		t.Run(name, func(t *testing.T) {
			a := newAnalysisDeletionRig(t)
			erase := scopeDeletions()[name].admit(t, a)
			s := a.serve(t)
			id := s.post(t, "key", analysisBody(analysisConfigJSON), 202, "")["id"].(string)
			if got := <-start(erase); got.err != nil || got.runs != 1 {
				t.Fatalf("%+v", got)
			}

			s.get(t, id, 410, "RESOURCE_DELETED")
			for _, read := range everyRead() {
				s.readResult(t, read, id, 410, "RESOURCE_DELETED")
			}
			s.list(t, "", 410, "RESOURCE_DELETED")
			s.post(t, "key", analysisBody(analysisConfigJSON), 410, "RESOURCE_DELETED")
			s.send(t, s.request(t, http.MethodGet, s.listPath(""), s.foreign(analysisListScope), ""), 404, "RESOURCE_NOT_FOUND")
		})
	}
}

// What commits while a query runs is in neither its page nor its total.
func TestAnalysisRunQueriesReadOneSnapshot(t *testing.T) {
	a := newAnalysisRig(t)
	first := a.mustAdmit(t, a.command("first"))

	var during func()
	queries, err := runquery.New(runquery.Options{
		Pool: a.pool, Snapshot: a.snapshotRunner(t),
		BindAccess: func(scope *database.Scope) record.Access {
			return &interleaved{Access: recordaccess.Bind(a.pool, scope), during: &during}
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	input := query.ListQuery{OwnerID: owner, BookID: strconv.FormatInt(a.book, 10), Size: query.DefaultPageSize}
	during = func() { a.threeRuns(t) }
	page, err := queries.List(a.ctx, input)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatal("page saw a later commit", page.Total, len(page.Items), err)
	}
	during = func() {
		a.exec(t, `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=$1`, a.session)
	}
	if page, err = queries.List(a.ctx, input); err != nil || page.Total != 4 || len(page.Items) != 4 {
		t.Fatal("page saw a later deletion", page.Total, len(page.Items), err)
	}
	during = nil
	if page, err = queries.List(a.ctx, input); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatal("page missed the committed deletion", page.Total, len(page.Items), err)
	}

	// A READ COMMITTED Runner cannot give one snapshot, so nothing is read with it.
	weak, err := runquery.New(runquery.Options{
		Pool: a.pool, Snapshot: a.runner,
		BindAccess: func(scope *database.Scope) record.Access { return recordaccess.Bind(a.pool, scope) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := weak.List(a.ctx, input); err != query.ErrUnavailable {
		t.Fatal(err)
	}
}

// interleaved commits something else right after the Book guard of the query.
type interleaved struct {
	record.Access
	during *func()
}

func (i *interleaved) CheckBook(ctx context.Context, ownerID, bookID int64) error {
	err := i.Access.CheckBook(ctx, ownerID, bookID)
	if run := *i.during; run != nil {
		run()
	}
	return err
}
