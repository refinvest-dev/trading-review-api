package importcreate_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

const sessionGetPath = "/internal/trading-review/v1/import-sessions/"

func sessionRequest(t *testing.T, base, path, method, token string, body io.Reader) *http.Request {
	t.Helper()
	r, err := http.NewRequest(method, base+sessionGetPath+path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Traceparent", importTrace)
	r.Header.Set("Baggage", "discard=1")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	return r
}

func sessionResponseAt(t *testing.T, client *http.Client, r *http.Request, status int, code string) map[string]any {
	t.Helper()
	response, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	var result map[string]any
	if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" ||
		response.Header.Get("Content-Type") != "application/json" || json.NewDecoder(response.Body).Decode(&result) != nil {
		t.Fatalf("Session GET status = %d, want %d with uncached JSON", response.StatusCode, status)
	}
	if status != 200 && (len(result) != 4 || result["code"] != code ||
		result["traceId"] != importTrace[3:35] || result["retryable"] != (status >= 503)) {
		t.Fatal("unexpected Session GET error", result)
	}
	return result
}

func TestImportSessionGETUsesCurrentAuthorityAndSharedProjection(t *testing.T) {
	h := admissionSetup(t)
	identity := newImportHTTPIdentity(t)
	identity.options.Callers[0].GetImportSessionAllowed = true

	var reads atomic.Int32
	settings := h.pool.Config()
	settings.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "WITH requested AS") {
			reads.Add(1)
		}
	})
	pool, err := pgxpool.NewWithConfig(h.ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	module, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("Import cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}

	options := h.options(t)
	creation := importing.AdmissionOptions{
		NextID: options.NextID, Now: options.Now, ResolvePins: options.ResolvePins, ReplayProbeTimeout: options.ReplayProbeTimeout,
	}
	handler, close, err := module.NewOwnerRuntimeHTTP(runner, identity.options, nil, nil, tradingrecord.OwnerListSelection{}, nil, nil, true, &creation, nil, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })

	readToken := identity.sign(importAudience, importGetScope)
	createToken := identity.sign(importAudience, importScope)
	get := func(path, token string, body io.Reader, status int, code string) map[string]any {
		t.Helper()
		r := sessionRequest(t, server.URL, path, http.MethodGet, token, body)
		return sessionResponseAt(t, server.Client(), r, status, code)
	}

	postImport(t, server, readToken, "invalid", importBody, 401, "USER_DELEGATION_INVALID")
	get("1", createToken, nil, 401, "USER_DELEGATION_INVALID")
	get("1", identity.sign(importAudience, "trading-review:import:read"), nil, 401, "USER_DELEGATION_INVALID")
	if identity.calls.Load() != 0 || reads.Load() != 0 {
		t.Fatal("cross-profile credentials reached authority or PostgreSQL")
	}

	created := postImport(t, server, createToken, "get-fixture", importBody, 201, "")
	id := created["id"].(string)
	before := reads.Load()
	identity.wrongScope.Store(true)
	get(id, readToken, nil, 503, "AUTHORITY_UNAVAILABLE")
	identity.wrongScope.Store(false)
	identity.denied.Store(true)
	get(id, readToken, nil, 403, "MEMBER_ACCESS_DENIED")
	identity.denied.Store(false)

	for _, invalid := range []string{"0", "01", "9223372036854775808", "%31", "%31%2f2", id + "?owner=1", id + "?"} {
		get(invalid, readToken, nil, 400, "REQUEST_INVALID")
	}
	get(id, readToken, strings.NewReader("{}"), 400, "REQUEST_INVALID")
	if reads.Load() != before {
		t.Fatal("denial, invalid input or mismatched authority reply reached PostgreSQL")
	}

	view := get(id, readToken, nil, 200, "")
	if !reflect.DeepEqual(view, created) {
		t.Fatal("GET and POST returned different Session projections")
	}
	if _, err := h.other.Exec(h.ctx, `UPDATE trading_import_sessions SET status='VALIDATING',validation_started_at=created_at`); err != nil {
		t.Fatal(err)
	}
	if view := get(id, readToken, nil, 200, ""); view["status"] != "VALIDATING" || view["validationStartedAt"] == nil {
		t.Fatal("GET did not return current progress")
	}

	foreign := identity.signFor(importAudience, importGetScope, "9007199254740994")
	get(id, foreign, nil, 404, "RESOURCE_NOT_FOUND")
	if _, err := h.other.Exec(h.ctx, `UPDATE trading_import_sessions SET deletion_pending=true`); err != nil {
		t.Fatal(err)
	}
	get(id, readToken, nil, 410, "RESOURCE_DELETED")
	get(id, foreign, nil, 404, "RESOURCE_NOT_FOUND")
	if count(t, h, "trading_import_sessions") != 1 || count(t, h, "trading_idempotency") != 1 {
		t.Fatal("GET generated creation state")
	}
}

func TestImportSessionGETMainIndependentSelection(t *testing.T) {
	h := admissionSetup(t)
	created, err := h.admission(t, nil)(h.ctx, request(), 1)
	if err != nil {
		t.Fatal(err)
	}
	identity := newImportHTTPIdentityAt(t, time.Now, nil)
	token := identity.sign(importAudience, importGetScope)
	for _, tc := range []struct {
		name                    string
		selected, grant, reject bool
		status                  int
		code                    string
	}{
		{name: "disabled", status: 404, code: "RESOURCE_NOT_FOUND"},
		{name: "denied", selected: true, status: 403, code: "CALLER_NOT_ALLOWED"},
		{name: "grant-without-selection", grant: true, reject: true},
		{name: "read-only", selected: true, grant: true, status: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newImportMainFixture(t, h, identity)
			for _, setting := range []string{"importCreateEnabled", "importCreateSettings", "snowflakeNode", "snowflakeTimeout"} {
				delete(f.settings, setting)
			}
			for _, env := range []string{importPinDirectory, "TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT",
				"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE", "TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256"} {
				delete(f.values, env)
			}
			f.settings["metadataEnabled"] = !tc.selected
			if tc.selected {
				f.settings["importSessionGetEnabled"] = true
			}
			caller := f.settings["callers"].([]any)[0].(map[string]any)
			delete(caller, "createImportAllowed")
			caller["getImportSessionAllowed"] = tc.grant

			before := identity.calls.Load()
			if tc.reject {
				log := importMainLog{listening: make(chan string, 1), draining: make(chan struct{})}
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if code := bootstrap.Main(ctx, config.API, f.lookup(t), log); code != 1 || len(log.listening) != 0 {
					t.Fatal("invalid read setup reached the listener")
				}
			} else {
				base, _, _, _ := startImportMain(t, f.lookup(t))
				r := sessionRequest(t, base, created.ID, http.MethodGet, token, nil)
				view := sessionResponseAt(t, f.client, r, tc.status, tc.code)
				if tc.grant && view["id"] != created.ID {
					t.Fatal("selected GET did not read the existing Session")
				}
			}

			if tc.selected && tc.grant {
				before++
			}
			if identity.calls.Load() != before {
				t.Fatal("unexpected Member check count")
			}
		})
	}
}

func TestImportSessionGETDistinguishesAuthorityAndRequestDeadlines(t *testing.T) {
	h := admissionSetup(t)
	identity := newImportHTTPIdentityAt(t, func() time.Time { return instant }, func(ctx context.Context, _ int32) {
		<-ctx.Done()
	})
	token := identity.sign(importAudience, importGetScope)

	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		status  int
		code    string
	}{
		{name: "authority", timeout: time.Second, status: 503, code: "AUTHORITY_UNAVAILABLE"},
		{name: "request", timeout: 150 * time.Millisecond, status: 504, code: "REQUEST_DEADLINE_EXCEEDED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := identity.options
			options.Callers[0].CreateImportAllowed = false
			options.Callers[0].GetImportSessionAllowed = true
			options.RequestTimeout = tc.timeout
			options.AuthorityTimeout = 150 * time.Millisecond
			handler, close, err := module.NewOwnerRuntimeHTTP(h.runner, options, nil, nil, tradingrecord.OwnerListSelection{}, nil, nil, true, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewTLSServer(handler)
			t.Cleanup(func() { server.Close(); close() })

			r := sessionRequest(t, server.URL, "1", http.MethodGet, token, nil)
			sessionResponseAt(t, server.Client(), r, tc.status, tc.code)
		})
	}
}
