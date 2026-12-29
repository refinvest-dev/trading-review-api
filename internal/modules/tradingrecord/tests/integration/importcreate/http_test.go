package importcreate_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const (
	importAudience      = "refinvest:trading-review:import:v1"
	importScope         = "trading-review:import:create"
	importGetScope      = "trading-review:import:session:read"
	importListScope     = "trading-review:import:sessions:list"
	importUploadScope   = "trading-review:import:upload"
	importValidateScope = "trading-review:import:validate"
	bookScope           = "trading-review:owner:books:create"
	importTrace         = "00-12345678901234567890123456789012-1234567890123456-01"
	importBody          = `{"sourceTimezone":"Asia/Seoul","reviewTimezone":"America/New_York","declaredPositionMode":"ONE_WAY","clientRequestReference":"😀�"}`
)

type importHTTPIdentity struct {
	options        tradingrecord.OwnerQueryAdmissionOptions
	sign           func(audience, scope string) string
	signFor        func(audience, scope, subject string) string
	calls          atomic.Int32
	wrongScope     atomic.Bool
	denied         atomic.Bool
	tlsCertificate tls.Certificate
}

func newImportHTTPIdentity(t *testing.T) *importHTTPIdentity {
	t.Helper()
	return newImportHTTPIdentityAt(t, func() time.Time { return instant }, nil)
}

func newImportHTTPIdentityAt(t *testing.T, clock func() time.Time, beforeReply func(context.Context, int32)) *importHTTPIdentity {
	t.Helper()
	f := &importHTTPIdentity{}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://fixture.invalid/import"
	f.signFor = func(audience, scope, subject string) string {
		now := clock().Unix()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer, "aud": audience, "scope": scope, "jti": "import-fixture", "sub": subject,
			"act": map[string]string{"sub": "core-api"}, "iat": now, "nbf": now, "exp": now + 60,
		})
		token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "import-key"
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}

	f.sign = func(audience, scope string) string { return f.signFor(audience, scope, request().OwnerID) }

	authority := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := f.calls.Add(1)
		var input struct{ Delegation, ExpectedActor, CheckID string }
		if r.Method != http.MethodPost || r.URL.Path != "/internal/trading-review/v1/delegations/check" ||
			r.Header.Get("Authorization") != "Bearer "+strings.Repeat("B", 43) || r.Header.Get("Baggage") != "" ||
			!strings.HasPrefix(r.Header.Get("Traceparent"), importTrace[:36]) || r.Header.Get("Traceparent") == importTrace ||
			json.NewDecoder(r.Body).Decode(&input) != nil || input.ExpectedActor != "core-api" || input.CheckID == "" {
			t.Error("invalid Import authority call")
			w.WriteHeader(400)
			return
		}
		parts := strings.Split(input.Delegation, ".")
		if len(parts) != 3 {
			t.Error("invalid token in authority fixture")
			w.WriteHeader(400)
			return
		}
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &claims) != nil {
			t.Error("invalid authority claims")
			w.WriteHeader(400)
			return
		}
		switch string(claims["scope"]) {
		case `"` + importScope + `"`, `"` + importGetScope + `"`, `"` + importListScope + `"`, `"` + importUploadScope + `"`, `"` + importValidateScope + `"`, `"` + importRetryScope + `"`,
			`"` + analysisAdmitScope + `"`, `"` + analysisGetScope + `"`, `"` + analysisListScope + `"`,
			`"` + analysisReviewScope + `"`, `"` + analysisMetricScope + `"`, `"` + analysisUnitsScope + `"`,
			`"` + analysisUnitScope + `"`, `"` + analysisPairsScope + `"`,
			`"` + analysisEvidenceScope + `"`,
			`"` + ledgerGetScope + `"`, `"` + ledgerListScope + `"`:
		default:
			t.Error("wrong scope reached authority fixture")
			w.WriteHeader(400)
			return
		}

		if beforeReply != nil {
			beforeReply(r.Context(), call)
		}
		digest := sha256.Sum256([]byte(input.Delegation))
		reply := map[string]any{"active": true, "checkId": input.CheckID, "actor": input.ExpectedActor,
			"tokenSha256": hex.EncodeToString(digest[:]), "checkedAt": clock().UTC().Format(time.RFC3339Nano), "policyRevision": "1"}
		for _, name := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[name] = claims[name]
		}
		if f.wrongScope.Load() {
			reply["scope"] = bookScope
			if string(claims["scope"]) == `"`+importGetScope+`"` {
				reply["scope"] = importScope
			}
		}
		if f.denied.Load() {
			reply = map[string]any{"active": false, "checkId": input.CheckID,
				"tokenSha256": hex.EncodeToString(digest[:]), "checkedAt": clock().UTC().Format(time.RFC3339Nano)}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(authority.Close)
	f.tlsCertificate = authority.TLS.Certificates[0]

	trust := x509.NewCertPool()
	trust.AddCert(authority.Certificate())
	f.options = tradingrecord.OwnerQueryAdmissionOptions{
		Keys:    []tradingrecord.OwnerQueryVerificationKey{{Issuer: issuer, KID: "import-key", Public: &key.PublicKey}},
		Callers: []tradingrecord.OwnerQueryCaller{{ID: "core-api", Credentials: []string{strings.Repeat("A", 43)}, CreateImportAllowed: true}},
		Now:     clock, RequestTimeout: 5 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: authority.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: trust,
		AuthorityCredential: func(context.Context) (string, error) { return strings.Repeat("B", 43), nil },
		AuthorityTimeout:    time.Second, AuthorityConnections: 2,
	}
	return f
}

func (h *harness) serveImportHTTP(t *testing.T, pool *pgxpool.Pool, options tradingrecord.OwnerQueryAdmissionOptions) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("Import HTTP cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	base := h.options(t)
	creation := importing.AdmissionOptions{NextID: base.NextID, Now: base.Now, ResolvePins: base.ResolvePins, ReplayProbeTimeout: base.ReplayProbeTimeout}
	handler, close, err := module.NewImportCreateHTTP(runner, options, creation)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}

func postImport(t *testing.T, server *httptest.Server, token, key, body string, status int, code string) map[string]any {
	t.Helper()
	return postImportAt(t, server.Client(), server.URL, token, key, body, status, code)
}

func newImportRequest(t *testing.T, base, token, key, body string) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, base+"/internal/trading-review/v1/books/"+request().BookID+"/imports", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Traceparent", importTrace)
	r.Header.Set("Baggage", "discard=1")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	return r
}

func postImportAt(t *testing.T, client *http.Client, base, token, key, body string, status int, code string) map[string]any {
	t.Helper()
	response, err := client.Do(newImportRequest(t, base, token, key, body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var bodyMap map[string]any
	if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" || json.NewDecoder(response.Body).Decode(&bodyMap) != nil {
		t.Fatal("unexpected Import HTTP response", response.StatusCode, status)
	}
	if status != 201 && (len(bodyMap) != 4 || bodyMap["code"] != code || bodyMap["traceId"] != importTrace[3:35] || bodyMap["retryable"] != (status >= 503)) {
		t.Fatal("incorrect Import error mapping", bodyMap)
	}
	return bodyMap
}

func TestImportHTTPAuthorizesAndReturnsCurrentNativeSession(t *testing.T) {
	h := admissionSetup(t)
	identity := newImportHTTPIdentity(t)
	server := h.serveImportHTTP(t, h.pool, identity.options)
	good := identity.sign(importAudience, importScope)
	postImport(t, server, identity.sign("refinvest:trading-review:account-book:v1", bookScope), "fixture", importBody, 401, "USER_DELEGATION_INVALID")
	if identity.calls.Load() != 0 {
		t.Fatal("cross-profile request reached authority")
	}
	identity.wrongScope.Store(true)
	postImport(t, server, good, "fixture", importBody, 503, "AUTHORITY_UNAVAILABLE")
	identity.wrongScope.Store(false)
	postImport(t, server, good, "unsupported", strings.TrimSuffix(importBody, "}")+`,"dataPolicyVersion":"TEST_UNKNOWN"}`, 422, "VERSION_UNAVAILABLE")
	first := postImport(t, server, good, "fixture", importBody, 201, "")
	if first["status"] != "RECEIVED" || first["tradingBookId"] != request().BookID || len(first) != 22 || len(first["artifacts"].([]any)) != 0 {
		t.Fatal("incomplete received Session DTO", first)
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE trading_import_sessions SET status='VALIDATING',validation_started_at=created_at`); err != nil {
		t.Fatal(err)
	}
	replay := postImport(t, server, good, "fixture", strings.Replace(importBody, "😀", `\ud83d\ude00`, 1), 201, "")
	if replay["id"] != first["id"] || replay["status"] != "VALIDATING" || replay["validationStartedAt"] == nil || count(t, h, "trading_idempotency") != 1 || count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("Import HTTP retry did not return current original Session", replay)
	}
	if _, err := h.pool.Exec(h.ctx, `UPDATE auth_member_access SET allowed=false,revision=2 WHERE member_id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	postImport(t, server, good, "fixture", importBody, 403, "MEMBER_ACCESS_DENIED")
}

type importQueryStart func(pgx.TraceQueryStartData)

func (trace importQueryStart) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	trace(data)
	return ctx
}

func (importQueryStart) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestImportHTTPUnknownCommitRecoversUsingSameKey(t *testing.T) {
	h := admissionSetup(t)
	identity := newImportHTTPIdentity(t)
	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	config := h.pool.Config()
	config.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && h.ids.Load() > 9007199254741100 && fault.Load() == nil {
			fault.Store(wire.Arm(postgres.CommitResponseHidden, nil))
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, config)
	good := identity.sign(importAudience, importScope)
	failed := postImport(t, h.serveImportHTTP(t, wire.Pool, identity.options), good, "same-key", importBody, 503, "CREATE_IMPORT_SESSION_OUTCOME_UNKNOWN")
	if fault.Load() == nil || fault.Load().Tag() != "COMMIT" || failed["message"] != "ImportSession 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요." {
		t.Fatal("COMMIT loss did not produce known uncertainty")
	}
	replay := postImport(t, h.serveImportHTTP(t, h.pool, identity.options), good, "same-key", importBody, 201, "")
	if replay["id"] != "9007199254741101" || h.ids.Load() != 9007199254741101 || count(t, h, "trading_idempotency") != 1 || count(t, h, "trading_import_sessions") != 1 {
		t.Fatal("unknown commit replay did not resolve to original Session", replay)
	}
}
