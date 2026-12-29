package composition

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/coreauthority"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

const (
	routingIssuer     = "https://issuer.invalid/delegation"
	routingCredential = "A000000000000000000000000000000000000000000"
	routingNow        = int64(1794096000)

	bookImportsPath = "/internal/trading-review/v1/books/1/imports"
	sessionPath     = "/internal/trading-review/v1/import-sessions/1"
)

// importRoutes lists each Import operation in the order in which the owner handler selects it.
var importRoutes = []struct {
	name, method, path, scope string
	enable                    func(*OwnerAdmissionOptions)
}{
	{"create", http.MethodPost, bookImportsPath, authority.ImportCreateScope, func(o *OwnerAdmissionOptions) {
		o.CreateImport = func(context.Context, importcreate.Command, int64) (importsession.SessionView, error) {
			panic("unauthorized create")
		}
	}},
	{"validate", http.MethodPost, sessionPath + "/validation", authority.ImportValidateScope, func(o *OwnerAdmissionOptions) {
		o.ValidateImport = func(context.Context, importvalidate.Command) (importsession.SessionView, error) {
			panic("unauthorized validate")
		}
	}},
	{"retry", http.MethodPost, sessionPath + "/retry", authority.ImportRetryScope, func(o *OwnerAdmissionOptions) {
		o.RetryImport = func(context.Context, importretry.Command) (importsession.SessionView, error) {
			panic("unauthorized retry")
		}
	}},
	{"get", http.MethodGet, sessionPath, authority.ImportSessionGetScope, func(o *OwnerAdmissionOptions) {
		o.GetImportSession = func(context.Context, importsession.Query) (importsession.SessionView, error) {
			panic("unauthorized get")
		}
	}},
	{"list", http.MethodGet, bookImportsPath, authority.ImportSessionListScope, func(o *OwnerAdmissionOptions) {
		o.ListImportSessions = func(context.Context, importsession.ListQuery) (importsession.Page, error) {
			panic("unauthorized list")
		}
		o.ImportSessionListResponseBytes = 4096
	}},
	{"upload", http.MethodPost, sessionPath + "/artifacts", authority.ImportArtifactUploadScope, func(o *OwnerAdmissionOptions) {
		o.UploadArtifact = func(context.Context, string, string, int64, importartifact.ReadUpload) (importartifact.Result, error) {
			panic("unauthorized upload")
		}
	}},
}

// The caller has no operation permission. A request is therefore denied before the
// authority check, and only the operation whose scope the token carries answers
// CALLER_NOT_ALLOWED. Every other Import operation answers USER_DELEGATION_INVALID.
func routingOptions(t *testing.T, key *rsa.PrivateKey) OwnerAdmissionOptions {
	t.Helper()
	return OwnerAdmissionOptions{
		Keys:           []OwnerAdmissionKey{{Issuer: routingIssuer, KID: "k1", Public: &key.PublicKey}},
		Callers:        []OwnerAdmissionCaller{{ID: "core-api", Credentials: []string{routingCredential}}},
		Now:            func() time.Time { return time.Unix(routingNow, 0) },
		RequestTimeout: 10 * time.Second, MaxInFlight: 1,
		AuthorityEndpoint:   "https://authority.invalid" + coreauthority.Path,
		AuthorityCredential: func(context.Context) (string, error) { return "", errors.New("unexpected authority call") },
		AuthorityTimeout:    time.Second, AuthorityConnections: 1,
	}
}

func routingKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func routingRequest(t *testing.T, key *rsa.PrivateKey, method, path, scope string) *http.Request {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": routingIssuer, "aud": authority.ImportAudience, "sub": "1", "act": map[string]string{"sub": "core-api"},
		"scope": scope, "iat": routingNow, "nbf": routingNow, "exp": routingNow + 60, "jti": "routing",
	})
	token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "k1"
	compact, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(method, "https://go.invalid"+path, nil)
	r.Header.Set("Authorization", "Bearer "+routingCredential)
	r.Header.Set("X-RefInvest-User-Delegation", compact)
	r.Header.Set("Idempotency-Key", "routing-key")
	return r
}

func openRouting(t *testing.T, options OwnerAdmissionOptions) http.Handler {
	t.Helper()
	handler, close, err := NewOwnerHTTP(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	return handler
}

func requireRouted(t *testing.T, handler http.Handler, r *http.Request) {
	t.Helper()
	requireErrorCode(t, handler, r, http.StatusForbidden, "CALLER_NOT_ALLOWED")
}

func requireErrorCode(t *testing.T, handler http.Handler, r *http.Request, status int, code string) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	var body struct{ Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != status || body.Code != code {
		t.Fatalf("%s %s: status=%d body=%q, want %d %s", r.Method, r.URL, w.Code, w.Body, status, code)
	}
}

func requireUnmatched(t *testing.T, handler http.Handler, r *http.Request) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Type") != "application/json" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%s %s: status=%d headers=%v body=%q", r.Method, r.URL, w.Code, w.Header(), w.Body)
	}
}

func TestImportRoutingSelectsEachEnabledOperation(t *testing.T) {
	key := routingKey(t)
	all := routingOptions(t, key)
	for _, route := range importRoutes {
		route.enable(&all)
	}
	combined := openRouting(t, all)

	for _, enabled := range importRoutes {
		t.Run(enabled.name, func(t *testing.T) {
			requireRouted(t, combined, routingRequest(t, key, enabled.method, enabled.path, enabled.scope))

			options := routingOptions(t, key)
			enabled.enable(&options)
			alone := openRouting(t, options)
			for _, route := range importRoutes {
				r := routingRequest(t, key, route.method, route.path, route.scope)
				if route.name == enabled.name {
					requireRouted(t, alone, r)
				} else {
					requireUnmatched(t, alone, r)
				}
			}
		})
	}
}

func TestImportRoutingRejectsOtherPathsAndMethods(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	for _, route := range importRoutes {
		route.enable(&options)
	}
	handler := openRouting(t, options)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, bookImportsPath},
		{http.MethodHead, bookImportsPath},
		{http.MethodDelete, sessionPath},
		{http.MethodPost, sessionPath},
		{http.MethodGet, sessionPath + "/validation"},
		{http.MethodGet, sessionPath + "/artifacts"},
		{http.MethodGet, bookImportsPath + "/"},
		{http.MethodGet, "/internal/trading-review/v1/books//imports"},
		{http.MethodGet, "/internal/trading-review/v1/import-sessions/"},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/1/2/artifacts"},
		{http.MethodGet, "/"},
	} {
		requireUnmatched(t, handler, routingRequest(t, key, tc.method, tc.path, authority.ImportCreateScope))
	}
}

// Create matches the decoded path and List the escaped path, so an escaped slash
// in the Book segment reaches only List, where the ID check rejects it.
func TestImportRoutingKeepsEscapedPathMatching(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	for _, route := range importRoutes {
		route.enable(&options)
	}
	handler := openRouting(t, options)
	const escapedSlash = "/internal/trading-review/v1/books/1%2F2/imports"

	requireUnmatched(t, handler, routingRequest(t, key, http.MethodPost, escapedSlash, authority.ImportCreateScope))
	requireRouted(t, handler, routingRequest(t, key, http.MethodGet, escapedSlash, authority.ImportSessionListScope))
	requireRouted(t, handler, routingRequest(t, key, http.MethodPost,
		"/internal/trading-review/v1/books/%31/imports", authority.ImportCreateScope))
}

func TestImportRoutingLeavesUnmatchedRequestsToTheOwnerFallback(t *testing.T) {
	key := routingKey(t)
	options := routingOptions(t, key)
	for _, route := range importRoutes {
		route.enable(&options)
	}
	options.CreateAccount = func(context.Context, accountcreate.Command, int64) (accountcreate.Result, error) {
		panic("unauthorized account creation")
	}
	withoutReads := openRouting(t, options)
	requireUnmatched(t, withoutReads, routingRequest(t, key, http.MethodGet, "/", authority.ImportCreateScope))

	options.Account = func(context.Context, ownerquery.Request) (ownerquery.Account, error) { panic("unauthorized account") }
	options.Book = func(context.Context, ownerquery.Request) (ownerquery.Book, error) { panic("unauthorized book") }
	withReads := openRouting(t, options)
	requireErrorCode(t, withReads, routingRequest(t, key, http.MethodGet, "/", authority.ImportCreateScope),
		http.StatusNotFound, "RESOURCE_NOT_FOUND")
	for _, route := range importRoutes {
		requireRouted(t, withReads, routingRequest(t, key, route.method, route.path, route.scope))
	}
}

func TestImportListRoutingRequiresAResponseBudget(t *testing.T) {
	options := routingOptions(t, routingKey(t))
	for _, route := range importRoutes {
		route.enable(&options)
	}
	options.ImportSessionListResponseBytes = 0
	if handler, close, err := NewOwnerHTTP(options); handler != nil || close != nil || !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("handler=%v err=%v", handler, err)
	}
}

func TestImportCreateHTTPServesOnlyCreation(t *testing.T) {
	key := routingKey(t)
	admit := func(context.Context, importcreate.Command, int64) (importsession.SessionView, error) {
		panic("unauthorized create")
	}
	handler, close, err := NewImportCreateHTTP(routingOptions(t, key), admit)
	if err != nil {
		t.Fatal(err)
	}
	defer close()

	for _, route := range importRoutes {
		r := routingRequest(t, key, route.method, route.path, route.scope)
		if route.name == "create" {
			requireRouted(t, handler, r)
		} else {
			requireUnmatched(t, handler, r)
		}
	}
}
