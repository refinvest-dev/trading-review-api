package importcreate_test

import (
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The public form of a COMPLETED Run (D10-6, unit U9). Nothing publishes a result yet, so its rows are written here.

// storeResultHeader writes the header the public form of a Run names. Its hashes differ for every result.
func (a analysisRig) storeResultHeader(t *testing.T, runID, resultID int64, status string) {
	t.Helper()
	a.exec(t, `INSERT INTO trading_analysis_results (run_id,result_id,status,claim_epoch,payload_id,byte_size,
payload_sha256,result_hash,evidence_hash,counts_json,section_digests_json,result_schema_version,
result_hash_specification_version,created_at,published_at)
VALUES ($1,$2,$3::text,1,'payload',4,repeat('b',64),$4,$5,'{}','[]','TRADING_ANALYTICS_RESULT_SCHEMA_V2',
'TRADING_ANALYTICS_RESULT_HASH_V2',clock_timestamp(),CASE WHEN $3::text='PUBLISHED' THEN clock_timestamp() END)`,
		runID, resultID, status, resultHashOf("a", resultID), resultHashOf("c", resultID))
}

func resultHashOf(fill string, resultID int64) string {
	id := strconv.FormatInt(resultID, 10)
	return id + strings.Repeat(fill, 64-len(id))
}

// mustNameResult checks that body is the Run before its completion with the completed members and no others.
func mustNameResult(t *testing.T, body, before map[string]any, resultID int64) {
	t.Helper()
	want := map[string]any{}
	for name, value := range before {
		want[name] = value
	}
	want["status"], want["progressStage"], want["completedAt"] = "COMPLETED", "TERMINAL", before["createdAt"]
	want["resultId"] = strconv.FormatInt(resultID, 10)
	want["resultHash"], want["evidenceHash"] = resultHashOf("a", resultID), resultHashOf("c", resultID)
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("completed Run = %v, want %v", body, want)
	}
}

func TestAnalysisHTTPServesCompletedRunsWithTheirResults(t *testing.T) {
	const firstResult, secondResult int64 = 9007199254740993, 9007199254740995
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	runs := s.threeRuns(t)
	before := map[string]map[string]any{}
	ids := []string{}
	for _, run := range runs {
		id := strconv.FormatInt(run.ID, 10)
		ids, before[id] = append(ids, id), s.get(t, id, 200, "")
	}

	s.finish(t, runs[0].ID, "COMPLETED")
	s.storeResultHeader(t, runs[0].ID, firstResult, "PUBLISHED")
	s.finish(t, runs[2].ID, "COMPLETED")
	s.storeResultHeader(t, runs[2].ID, secondResult, "PUBLISHED")
	// A stage that is sealed and not published stays unseen: the Run has not completed.
	s.exec(t, `UPDATE trading_analysis_runs SET status='RUNNING',progress_stage='PERSISTING_RESULT' WHERE id=$1`, runs[1].ID)
	s.storeResultHeader(t, runs[1].ID, 5, "SEALED")

	mustNameResult(t, s.get(t, ids[0], 200, ""), before[ids[0]], firstResult)
	mustNameResult(t, s.get(t, ids[2], 200, ""), before[ids[2]], secondResult)
	running := s.get(t, ids[1], 200, "")
	if running["status"] != "RUNNING" || len(running) != len(before[ids[1]]) {
		t.Fatal("running Run", running)
	}

	// The list gives every Run its own result.
	page := s.list(t, "", 200, "")
	if got := listedIDs(t, page); page["total"] != 3.0 || len(got) != 3 {
		t.Fatal("list", page)
	}
	for _, item := range page["items"].([]any) {
		listed := item.(map[string]any)
		if read := s.get(t, listed["id"].(string), 200, ""); !reflect.DeepEqual(listed, read) {
			t.Fatal("list differs from GET", listed, read)
		}
	}

	// The key of the Run and a new key for the same execution both answer the completed Run.
	config := string(replaced(t, analysisConfigJSON, `"2025-02-01T00:00:00Z"`, `"2025-02-02T00:00:00Z"`))
	mustNameResult(t, s.post(t, "run-02", analysisBody(config), 202, ""), before[ids[0]], firstResult)
	mustNameResult(t, s.post(t, "another", analysisBody(config), 202, ""), before[ids[0]], firstResult)
	s.mustStore(t, 3, 4)

	// A deletion that has already removed the results answers by the access and not by the missing rows.
	s.exec(t, `UPDATE trading_import_sessions SET deletion_pending=true WHERE id=$1`, s.session)
	s.exec(t, `DELETE FROM trading_analysis_results`)
	s.get(t, ids[0], 410, "RESOURCE_DELETED")
	if page := s.list(t, "", 200, ""); page["total"] != 0.0 {
		t.Fatal("list during the deletion", page)
	}
	s.post(t, "run-02", analysisBody(config), 410, "RESOURCE_DELETED")
}

// A COMPLETED Run that cannot name a published result is a fault everywhere, and a request that met it leaves no key.
func TestAnalysisHTTPRefusesACompletedRunWithoutItsResult(t *testing.T) {
	s := newAnalysisRig(t).serve(t)
	s.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := s.mustAdmit(t, s.command("key"))
	s.finish(t, run.ID, "COMPLETED")
	id := strconv.FormatInt(run.ID, 10)

	for _, c := range []struct {
		name  string
		store func(*testing.T)
	}{
		{"none", func(*testing.T) {}},
		{"staging", func(t *testing.T) { s.storeResultHeader(t, run.ID, 7, "STAGING") }},
		{"sealed", func(t *testing.T) { s.storeResultHeader(t, run.ID, 7, "SEALED") }},
		{"result hash", func(t *testing.T) {
			s.storeResultHeader(t, run.ID, 7, "PUBLISHED")
			s.exec(t, `UPDATE trading_analysis_results SET result_hash=repeat('Z',64)`)
		}},
		{"evidence hash", func(t *testing.T) {
			s.storeResultHeader(t, run.ID, 7, "PUBLISHED")
			s.exec(t, `UPDATE trading_analysis_results SET evidence_hash='short'`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.ddl(t, `DELETE FROM trading_analysis_results`)
			c.store(t)
			s.get(t, id, 500, "INTERNAL_ERROR")
			s.list(t, "", 500, "INTERNAL_ERROR")
			s.post(t, "key", analysisBody(analysisConfigJSON), 500, "INTERNAL_ERROR")
			s.post(t, "new", analysisBody(analysisConfigJSON), 500, "INTERNAL_ERROR")
			s.mustStore(t, 1, 1)
			// A request that conflicts with the Run is told so before its result is read.
			s.post(t, "key", `{"analysisConfig":`+analysisConfigJSON+`,"publishAsLatest":false}`,
				http.StatusConflict, "IDEMPOTENCY_PAYLOAD_CONFLICT")
		})
	}
}

// A publication that commits while the list runs is seen whole or not at all.
func TestAnalysisListReadsRunsAndResultsFromOneSnapshot(t *testing.T) {
	a := newAnalysisRig(t)
	a.installMigrations(t, "analysis/0012_result_storage.sql", "analysis/0015_result_pairs.sql")
	run := a.mustAdmit(t, a.command("key"))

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
	list := func() (statuses []string, results []bool) {
		t.Helper()
		page, err := queries.List(a.ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			statuses, results = append(statuses, item.Status), append(results, item.Result != nil)
		}
		return statuses, results
	}

	during = func() {
		a.finish(t, run.ID, "COMPLETED")
		a.storeResultHeader(t, run.ID, 7, "PUBLISHED")
	}
	if statuses, results := list(); !slices.Equal(statuses, []string{"PENDING"}) || results[0] {
		t.Fatal("the list saw a later publication", statuses, results)
	}
	// The same for rows that go away: the Run of the snapshot still has its result.
	during = func() { a.exec(t, `DELETE FROM trading_analysis_results`) }
	if statuses, results := list(); !slices.Equal(statuses, []string{"COMPLETED"}) || !results[0] {
		t.Fatal("the list lost the result of its snapshot", statuses, results)
	}
}
