package importcreate_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
)

const importRetryScope = "trading-review:import:retry"

func (r retryRig) serve(t *testing.T, identity *importHTTPIdentity, retry importretry.Execute, allowed bool) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	caller := &identity.options.Callers[0]
	caller.CreateImportAllowed, caller.ValidateImportAllowed, caller.RetryImportAllowed = false, true, allowed
	handler, close, err := module.NewOwnerRuntimeHTTP(r.runner, identity.options, nil, nil, tradingrecord.OwnerListSelection{},
		nil, nil, false, nil, nil, nil, nil, nil, r.validate, retry, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}

func (r retryRig) post(t *testing.T, server *httptest.Server, action, token, key, body string) (int, map[string]any) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/internal/trading-review/v1/import-sessions/"+
		strconv.FormatInt(r.session, 10)+"/"+action, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	request.Header.Set("X-RefInvest-User-Delegation", token)
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Traceparent", importTrace)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var result map[string]any
	if len(raw) > 0 && json.Unmarshal(raw, &result) != nil || len(raw) > 0 && response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", response.StatusCode, raw)
	}
	return response.StatusCode, result
}

func TestImportRetryHTTPUsesItsOwnScopeAndTheVerifiedOwner(t *testing.T) {
	r := newRetryRig(t)
	identity := newImportHTTPIdentity(t)
	server := r.serve(t, identity, r.retry, true)
	good := identity.sign(importAudience, importRetryScope)
	must := func(action, token, key, body string, status int, code string) map[string]any {
		t.Helper()
		got, result := r.post(t, server, action, token, key, body)
		if got != status || code != "" && result["code"] != code {
			t.Fatalf("%s: %d %v, want %d %s", action, got, result, status, code)
		}
		return result
	}
	before := r.rows(t)

	for _, scope := range []string{importScope, importGetScope, importListScope, importUploadScope, importValidateScope} {
		must("retry", identity.sign(importAudience, scope), "retry-1", "", 401, "USER_DELEGATION_INVALID")
	}
	must("retry", identity.sign("refinvest:trading-review:account-book:v1", importRetryScope), "retry-1", "", 401, "USER_DELEGATION_INVALID")
	must("validation", good, "retry-1", `{}`, 401, "USER_DELEGATION_INVALID")
	if identity.calls.Load() != 0 {
		t.Fatal("another operation's scope reached the authority")
	}
	identity.denied.Store(true)
	must("retry", good, "retry-1", "", 403, "MEMBER_ACCESS_DENIED")
	identity.denied.Store(false)
	must("retry", good, "retry-1", `{}`, 400, "REQUEST_INVALID")
	must("retry", good, "bad key", "", 400, "IDEMPOTENCY_KEY_INVALID")
	must("retry", identity.signFor(importAudience, importRetryScope, "9007199254740994"), "retry-1", "", 404, "RESOURCE_NOT_FOUND")
	if after := r.rows(t); after["trading_normalization_runs"] != before["trading_normalization_runs"] ||
		after["trading_idempotency"] != before["trading_idempotency"] {
		t.Fatal("a refused request changed state")
	}

	first := must("retry", good, "retry-1", "", 202, "")
	if first["status"] != "VALIDATING" || first["id"] != strconv.FormatInt(r.session, 10) || first["failure"] != nil {
		t.Fatal(first)
	}
	must("retry", good, "retry-1", "", 202, "")
	if r.count(t, "trading_normalization_runs") != 2 {
		t.Fatal("a replay admitted another Run")
	}

	r.failActiveRun(t)
	r.execute(t, `UPDATE trading_source_artifacts SET raw_expires_at=now() WHERE id=800`)
	gone := must("retry", good, "retry-2", "", 410, "SOURCE_ARTIFACT_EXPIRED")
	if gone["userAction"] != "REUPLOAD_REQUIRED" || gone["occurredAt"] == nil || gone["retryable"] != false {
		t.Fatal(gone)
	}
	r.execute(t, `UPDATE trading_import_sessions SET deletion_pending=true`)
	if gone = must("retry", good, "retry-2", "", 410, "RESOURCE_DELETED"); gone["userAction"] != "NONE" {
		t.Fatal(gone)
	}
}

func TestImportRetryHTTPIsClosedUntilItIsSelectedAndPermitted(t *testing.T) {
	r := newRetryRig(t)
	identity := newImportHTTPIdentity(t)
	if status, _ := r.post(t, r.serve(t, identity, nil, false), "retry", identity.sign(importAudience, importRetryScope), "retry-1", ""); status != 404 {
		t.Fatal("an unselected retry answered", status)
	}

	identity = newImportHTTPIdentity(t)
	status, result := r.post(t, r.serve(t, identity, r.retry, false), "retry", identity.sign(importAudience, importRetryScope), "retry-1", "")
	if status != 403 || result["code"] != "CALLER_NOT_ALLOWED" || identity.calls.Load() != 0 {
		t.Fatal(status, result)
	}
	if r.count(t, "trading_normalization_runs") != 1 {
		t.Fatal("a refused caller admitted a Run")
	}
}
