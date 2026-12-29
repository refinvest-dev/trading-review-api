package importcreate_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
)

func (r validateRig) serve(t *testing.T, identity *importHTTPIdentity) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	identity.options.Callers[0].CreateImportAllowed = false
	identity.options.Callers[0].ValidateImportAllowed = true
	handler, close, err := module.NewOwnerRuntimeHTTP(r.runner, identity.options, nil, nil, tradingrecord.OwnerListSelection{},
		nil, nil, false, nil, nil, nil, nil, nil, r.validate, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}

func (r validateRig) post(t *testing.T, server *httptest.Server, token, key, body string, status int, code string) map[string]any {
	t.Helper()
	url := server.URL + "/internal/trading-review/v1/import-sessions/" + strconv.FormatInt(r.session, 10) + "/validation"
	request, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	request.Header.Set("X-RefInvest-User-Delegation", token)
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Traceparent", importTrace)
	request.Header.Set("Baggage", "discard=1")
	request.Header.Set("X-Owner-ID", "9007199254740994")

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result map[string]any
	if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" || json.NewDecoder(response.Body).Decode(&result) != nil {
		t.Fatalf("validation HTTP status = %d, want %d", response.StatusCode, status)
	}
	if status != 202 && (len(result) != 4 || result["code"] != code || result["retryable"] != (status >= 503 || code == "CONCURRENT_MODIFICATION")) {
		t.Fatal("incorrect validation error mapping", result)
	}
	return result
}

func TestImportValidateHTTPUsesTheValidateProfileAndTheVerifiedOwner(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	identity := newImportHTTPIdentity(t)
	server := r.serve(t, identity)
	good := identity.sign(importAudience, importValidateScope)

	for _, scope := range []string{importScope, importGetScope, importListScope, importUploadScope} {
		r.post(t, server, identity.sign(importAudience, scope), "validate-1", `{}`, 401, "USER_DELEGATION_INVALID")
	}
	r.post(t, server, identity.sign("refinvest:trading-review:account-book:v1", importValidateScope), "validate-1", `{}`, 401, "USER_DELEGATION_INVALID")
	if identity.calls.Load() != 0 {
		t.Fatal("another operation's scope reached the authority")
	}
	r.assertNothingAdmitted(t)

	identity.wrongScope.Store(true)
	r.post(t, server, good, "validate-1", `{}`, 503, "AUTHORITY_UNAVAILABLE")
	identity.wrongScope.Store(false)
	identity.denied.Store(true)
	r.post(t, server, good, "validate-1", `{}`, 403, "MEMBER_ACCESS_DENIED")
	identity.denied.Store(false)
	r.assertNothingAdmitted(t)

	first := r.post(t, server, good, "validate-1", `{}`, 202, "")
	if first["status"] != "VALIDATING" || first["id"] != strconv.FormatInt(r.session, 10) || first["validationStartedAt"] == nil {
		t.Fatal("incomplete validating Session DTO", first)
	}
	var owner64 int64
	if err := r.pool.QueryRow(r.ctx, `SELECT owner_member_id FROM trading_normalization_runs`).Scan(&owner64); err != nil || owner64 != owner {
		t.Fatalf("the Run took its owner from somewhere other than the verified delegation: %d %v", owner64, err)
	}

	again := r.post(t, server, good, "validate-1", `{}`, 202, "")
	if again["id"] != first["id"] || r.count(t, "trading_normalization_runs") != 1 {
		t.Fatal("replay did not converge on the original admission")
	}
	r.post(t, server, good, "validate-1", `{"targetVersionSet":{"x":"y"}}`, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT")
	r.post(t, server, good, "validate-2", `{"targetVersionSet":{"x":"y"}}`, 422, "VERSION_UNAVAILABLE")
	r.post(t, server, good, "validate-3", `{"targetVersionSet":"x"}`, 400, "REQUEST_INVALID")
	r.post(t, server, good, "bad key", `{}`, 400, "IDEMPOTENCY_KEY_INVALID")

	foreign := identity.signFor(importAudience, importValidateScope, "9007199254740994")
	r.post(t, server, foreign, "validate-4", `{}`, 404, "RESOURCE_NOT_FOUND")
	if r.count(t, "trading_normalization_runs") != 1 {
		t.Fatal("a refused request created a Run")
	}
}

func TestImportValidateHTTPCallerPermissionIsItsOwn(t *testing.T) {
	r := newValidateRig(t, bothArtifacts...)
	identity := newImportHTTPIdentity(t)
	server := r.serveWithoutPermission(t, identity)

	r.post(t, server, identity.sign(importAudience, importValidateScope), "validate-1", `{}`, 403, "CALLER_NOT_ALLOWED")
	if identity.calls.Load() != 0 {
		t.Fatal("a caller without the validate permission reached the authority")
	}
	r.assertNothingAdmitted(t)
}

func (r validateRig) serveWithoutPermission(t *testing.T, identity *importHTTPIdentity) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(r.pool)
	if err != nil {
		t.Fatal(err)
	}
	identity.options.Callers[0].ValidateImportAllowed = false
	identity.options.Callers[0].CreateImportAllowed = false
	identity.options.Callers[0].ReadAllowed = true
	handler, close, err := module.NewOwnerRuntimeHTTP(r.runner, identity.options, nil, nil, tradingrecord.OwnerListSelection{},
		nil, nil, false, nil, nil, nil, nil, nil, r.validate, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}
