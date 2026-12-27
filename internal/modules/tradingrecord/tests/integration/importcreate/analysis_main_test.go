package importcreate_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
)

// The analysis operations on the real API Main, selected by its settings file.

var analysisReadPermissions = []string{
	"getAnalysisRunAllowed", "listAnalysisRunsAllowed", "getAnalysisReviewAllowed", "getAnalysisMetricAllowed",
	"listAnalysisUnitsAllowed", "getAnalysisUnitAllowed", "listAnalysisPairsAllowed",
	"getAnalysisUnitEvidenceAllowed",
}

// analysisMain is the settings of a Main that serves nothing but the metadata reads yet.
type analysisMain struct {
	importMainFixture
	rig      analysisRig
	identity *importHTTPIdentity
	caller   map[string]any
}

func newAnalysisMain(t *testing.T, a analysisRig) analysisMain {
	t.Helper()
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	f := newImportMainFixture(t, a.harness, identity)
	for _, name := range []string{"importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
		delete(f.settings, name)
	}
	caller := f.settings["callers"].([]any)[0].(map[string]any)
	delete(caller, "createImportAllowed")
	f.settings["metadataEnabled"], caller["readAllowed"] = true, true

	return analysisMain{importMainFixture: f, rig: a, identity: identity, caller: caller}
}

func (m analysisMain) selectReads() {
	m.settings["analysisReadEnabled"] = true
	for _, name := range analysisReadPermissions {
		m.caller[name] = true
	}
}

func (m analysisMain) selectAdmission(t *testing.T) {
	t.Helper()
	m.settings["analysisAdmissionEnabled"], m.caller["admitAnalysisAllowed"] = true, true
	m.settings["snowflakeNode"], m.settings["snowflakeTimeout"] = 37, "1s"

	settings := admissionSettings(t, analysisMaxTrades)
	m.values["TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE"] = settings.VersionSetFile
	m.values["TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION"] = settings.TimezoneDatabaseVersion
	m.values["TRADING_REVIEW_ANALYSIS_MAX_TRADES"] = strconv.FormatInt(settings.MaxTrades, 10)
}

func (m analysisMain) start(t *testing.T) analysisHTTP {
	t.Helper()
	base, _, _, _ := startImportMain(t, m.lookup(t))
	return analysisHTTP{analysisRig: m.rig, identity: m.identity, base: base, client: m.client}
}

// mustNotStart runs Main until it gives up, which has to be before it listens.
func (m analysisMain) mustNotStart(t *testing.T) {
	t.Helper()
	log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if code := bootstrap.Main(ctx, config.API, m.lookup(t), log); code != 1 || len(log.listening) != 0 {
		t.Fatal("Main listened with invalid analysis settings", code)
	}
}

func newAnalysisMainRig(t *testing.T) analysisRig {
	t.Helper()
	a := newAnalysisRig(t)
	a.installMigrations(t, "analysis/0006_run_list_index.sql", "analysis/0012_result_storage.sql",
		"analysis/0015_result_pairs.sql")
	a.ddl(t, `CREATE TABLE trading_review_snowflake_nodes(node_id bigint PRIMARY KEY,last_millisecond bigint NOT NULL,
sequence bigint NOT NULL); INSERT INTO trading_review_snowflake_nodes VALUES (37,-1,0)`)

	return a
}

func (s analysisHTTP) mustReadResults(t *testing.T, id string) {
	t.Helper()
	for _, read := range everyRead() {
		s.readResult(t, read, id, http.StatusOK, "")
	}
}

func TestAnalysisMainServesOnlyWhatItsSettingsSelect(t *testing.T) {
	a := newAnalysisMainRig(t)
	run := a.mustAdmit(t, a.command("stored"))
	a.showable(t, run.ID)
	id := strconv.FormatInt(run.ID, 10)
	body := analysisBody(strings.Replace(analysisConfigJSON, `"UTC"`, `"Asia/Seoul"`, 1))

	t.Run("nothing by default", func(t *testing.T) {
		s := newAnalysisMain(t, a).start(t)
		s.post(t, "main", body, 404, "RESOURCE_NOT_FOUND")
		s.get(t, id, 404, "RESOURCE_NOT_FOUND")
		// The metadata read owns every path under a Book and refuses the scope of another operation first.
		s.list(t, "", 401, "USER_DELEGATION_INVALID")
		for _, read := range everyRead() {
			s.readResult(t, read, id, 404, "RESOURCE_NOT_FOUND")
		}
		if s.identity.calls.Load() != 0 {
			t.Fatal("a route that is off asked the authority")
		}
	})

	t.Run("the reads without admission", func(t *testing.T) {
		m := newAnalysisMain(t, a)
		m.selectReads()
		s := m.start(t)
		s.get(t, id, 200, "")
		if page := s.list(t, "", 200, ""); page["total"] != 1.0 {
			t.Fatal("list", page)
		}
		s.mustReadResults(t, id)

		asked := s.identity.calls.Load()
		s.post(t, "main", body, 404, "RESOURCE_NOT_FOUND")
		if s.identity.calls.Load() != asked {
			t.Fatal("the admission that is off asked the authority")
		}
		a.mustStore(t, 1, 1)
	})

	t.Run("beside the other owner operations", func(t *testing.T) {
		m := newAnalysisMain(t, a)
		m.selectReads()
		m.settings["importSessionGetEnabled"], m.settings["importSessionListEnabled"] = true, true
		m.settings["importSessionListResponseBytes"] = 1 << 20
		m.caller["getImportSessionAllowed"], m.caller["listImportSessionsAllowed"] = true, true
		s := m.start(t)
		book := "/internal/trading-review/v1/books/" + strconv.FormatInt(a.book, 10)
		if page := s.list(t, "", 200, ""); page["total"] != 1.0 {
			t.Fatal("list", page)
		}
		s.send(t, s.request(t, http.MethodGet, book+"/imports", s.identity.sign(importAudience, importListScope), ""), 200, "")
		// Each operation still refuses the scope of its neighbour.
		s.send(t, s.request(t, http.MethodGet, book+"/imports", s.token(analysisListScope), ""), 401, "USER_DELEGATION_INVALID")
		s.send(t, s.request(t, http.MethodGet, s.listPath(""), s.identity.sign(importAudience, importListScope), ""), 401, "USER_DELEGATION_INVALID")
	})

	t.Run("no permission", func(t *testing.T) {
		m := newAnalysisMain(t, a)
		m.selectReads()
		m.selectAdmission(t)
		for _, name := range append([]string{"admitAnalysisAllowed"}, analysisReadPermissions...) {
			delete(m.caller, name)
		}
		s := m.start(t)
		s.post(t, "main", body, 403, "CALLER_NOT_ALLOWED")
		s.get(t, id, 403, "CALLER_NOT_ALLOWED")
		s.list(t, "", 403, "CALLER_NOT_ALLOWED")
		for _, read := range everyRead() {
			s.readResult(t, read, id, 403, "CALLER_NOT_ALLOWED")
		}
		a.mustStore(t, 1, 1)
	})

	t.Run("admission and the reads", func(t *testing.T) {
		m := newAnalysisMain(t, a)
		m.selectReads()
		m.selectAdmission(t)
		// Without the metadata reads another handler answers what no operation matches.
		m.settings["metadataEnabled"], m.caller["readAllowed"] = false, false
		s := m.start(t)
		s.mustReadResults(t, id)

		// A new Run needs the engine inputs that the Revision was published with, and the evidence read added one.
		a.exec(t, `DELETE FROM trading_ledger_analytics_supplement WHERE review_unit_id='unit-10'`)
		created := s.post(t, "main", body, 202, "")
		number, err := strconv.ParseInt(created["id"].(string), 10, 64)
		if err != nil || (number>>12)&1023 != 37 {
			t.Fatal("the Run ID is not of the configured node", created["id"])
		}
		if replay := s.post(t, "main", body, 202, ""); replay["id"] != created["id"] {
			t.Fatal("replay made another Run", replay["id"])
		}
		a.mustStore(t, 2, 2)
		s.get(t, created["id"].(string), 200, "")
		response, err := s.client.Do(s.request(t, http.MethodGet, "/internal/trading-review/v1/accounts/1",
			s.token(analysisGetScope), ""))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatal("a path of no operation", response.StatusCode)
		}
	})
}

func TestAnalysisMainRefusesIncompleteSettings(t *testing.T) {
	a := newAnalysisMainRig(t)
	for name, change := range map[string]func(analysisMain){
		"no version set": func(m analysisMain) { delete(m.values, "TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE") },
		"no time zone":   func(m analysisMain) { delete(m.values, "TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION") },
		"no trade limit": func(m analysisMain) { delete(m.values, "TRADING_REVIEW_ANALYSIS_MAX_TRADES") },
		"another version set": func(m analysisMain) {
			file := filepath.Join(t.TempDir(), "other.json")
			other := strings.Replace(string(approvedVersionSet(t)), "sha256:1111", "sha256:2222", 1)
			if err := os.WriteFile(file, []byte(other), 0600); err != nil {
				t.Fatal(err)
			}
			m.values["TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE"] = file
		},
		"no reads": func(m analysisMain) {
			delete(m.settings, "analysisReadEnabled")
			for _, name := range analysisReadPermissions {
				delete(m.caller, name)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newAnalysisMain(t, a)
			m.selectReads()
			m.selectAdmission(t)
			change(m)
			m.mustNotStart(t)
		})
	}
	a.mustStore(t, 0, 0)
}
