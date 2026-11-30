package bookcreate_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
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
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const (
	bookPathPrefix      = "/internal/trading-review/v1/accounts/"
	writeAudience       = "refinvest:trading-review:account-book:v1"
	bookCreateScope     = "trading-review:owner:books:create"
	accountCreateScope  = "trading-review:owner:accounts:create"
	readAudience        = "refinvest:trading-review:owner-query:v1"
	serviceCredential   = "abcdefghijklmnopqrstuv0123456789ABCDEFGHIJK"
	authorityCredential = "bcdefghijklmnopqrstuvw0123456789ABCDEFGHIJK"
	bookTraceParent     = "00-12345678901234567890123456789012-1234567890123456-01"
	bookBody            = `{"displayName":"한글 book","productFamily":"LINEAR_PERPETUAL","positionMode":"ONE_WAY","settlementAsset":"USDT","reviewTimezone":"Asia/Seoul"}`
)

type httpIdentity struct {
	options       record.OwnerQueryAdmissionOptions
	sign          func(audience, scope, actor string, seconds int64) string
	calls         atomic.Int32
	wrongRevision atomic.Bool
	wrongScope    atomic.Bool
}

func newHTTPIdentity(t *testing.T) *httpIdentity {
	t.Helper()
	identity := &httpIdentity{}
	authority := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity.calls.Add(1)
		var req struct{ Delegation, ExpectedActor, CheckID string }
		if r.Method != http.MethodPost || r.URL.Path != "/internal/trading-review/v1/delegations/check" ||
			r.Header.Get("Authorization") != "Bearer "+authorityCredential || r.Header.Get("Baggage") != "" ||
			!strings.HasPrefix(r.Header.Get("Traceparent"), bookTraceParent[:36]) || r.Header.Get("Traceparent") == bookTraceParent ||
			json.NewDecoder(r.Body).Decode(&req) != nil || req.ExpectedActor != "core-api" || req.CheckID == "" {
			t.Error("Book authority request or trace is invalid")
			w.WriteHeader(400)
			return
		}

		parts := strings.Split(req.Delegation, ".")
		if len(parts) != 3 {
			t.Error("invalid delegation reached Book authority")
			w.WriteHeader(400)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]json.RawMessage
		if err != nil || json.Unmarshal(payload, &claims) != nil || string(claims["scope"]) != `"`+bookCreateScope+`"` {
			t.Error("different operation reached Book authority")
			w.WriteHeader(400)
			return
		}
		digest := sha256.Sum256([]byte(req.Delegation))
		reply := map[string]any{
			"active": true, "checkId": req.CheckID, "tokenSha256": hex.EncodeToString(digest[:]),
			"checkedAt": metadata.Format(time.RFC3339Nano), "actor": req.ExpectedActor, "policyRevision": "1",
		}
		for _, field := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[field] = claims[field]
		}
		if identity.wrongRevision.Load() {
			reply["policyRevision"] = "2"
		}
		if identity.wrongScope.Load() {
			reply["scope"] = accountCreateScope
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error("writing Book authority fixture result failed")
		}
	}))
	t.Cleanup(authority.Close)

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.invalid/book-create"
	trust := x509.NewCertPool()
	trust.AddCert(authority.Certificate())
	identity.options = record.OwnerQueryAdmissionOptions{
		Keys:    []record.OwnerQueryVerificationKey{{Issuer: issuer, KID: "book-fixture", Public: &key.PublicKey}},
		Callers: []record.OwnerQueryCaller{{ID: "core-api", Credentials: []string{serviceCredential}, CreateBookAllowed: true}},
		Now:     func() time.Time { return metadata }, RequestTimeout: 4 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: authority.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: trust,
		AuthorityCredential: func(context.Context) (string, error) { return authorityCredential, nil },
		AuthorityTimeout:    time.Second, AuthorityConnections: 2,
	}
	identity.sign = func(aud, scope, actor string, seconds int64) string {
		t.Helper()
		now := metadata.Unix()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer, "aud": aud, "sub": request().OwnerID, "act": map[string]string{"sub": actor},
			"scope": scope, "iat": now, "nbf": now, "exp": now + seconds, "jti": "book-http-fixture",
		})
		token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "book-fixture"
		value, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	return identity
}

func (h *harness) serveBookHTTP(t *testing.T, pool *pgxpool.Pool, config record.OwnerQueryAdmissionOptions) *httptest.Server {
	t.Helper()
	module, err := record.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{
		CleanupTimeout: time.Second,
		ObserveCleanup: func(error) { t.Error("Book HTTP cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewBookCreateHTTP(runner, config, func(context.Context) (int64, error) { return h.ids.Add(1), nil })
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}

type bookPost struct {
	server     *httptest.Server
	token      string
	credential string
}

func (p bookPost) request(t *testing.T, parent, key, body string, status int, errorCode string) map[string]any {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, p.server.URL+bookPathPrefix+parent+"/books", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+p.credential)
	r.Header.Set("X-RefInvest-User-Delegation", p.token)
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("Content-Type", "application/json; charset=UTF-8")
	r.Header.Set("Traceparent", bookTraceParent)
	r.Header.Set("Baggage", "ignore=this")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	response, err := p.server.Client().Do(r)
	if err != nil {
		t.Fatal("Book TLS request failed", err)
	}
	defer response.Body.Close()

	var result map[string]any
	if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("WWW-Authenticate") != "" ||
		json.NewDecoder(response.Body).Decode(&result) != nil {
		t.Fatal("unexpected Book response status or headers", response.StatusCode, status)
	}
	if status == 201 {
		if len(result) != 9 || result["tradingAccountId"] != parent || result["status"] != "ACTIVE" || result["createdAt"] != metadata.Format(time.RFC3339Nano) {
			t.Fatal("unexpected Book response fields", result)
		}
	} else if len(result) != 4 || result["traceId"] != bookTraceParent[3:35] || result["code"] != errorCode ||
		result["retryable"] != (status == 503 || status == 504) {
		t.Fatal("unexpected Book error envelope", result)
	}
	return result
}

func TestBookHTTPAdmissionAndCurrentStorage(t *testing.T) {
	h := setup(t)
	identity := newHTTPIdentity(t)
	server := h.serveBookHTTP(t, h.pool, identity.options)
	good := identity.sign(writeAudience, bookCreateScope, "core-api", 60)
	parent, key := request().AccountID, request().Key
	post := bookPost{server, good, serviceCredential}

	for _, tc := range []struct {
		aud, scope, actor string
		seconds           int64
	}{
		{writeAudience, accountCreateScope, "core-api", 60}, {writeAudience, "trading-review:owner:create", "core-api", 60},
		{readAudience, "trading-review:owner:books:list", "core-api", 60}, {readAudience, bookCreateScope, "core-api", 60},
		{writeAudience, bookCreateScope, "gateway", 60}, {writeAudience, bookCreateScope, "core-api", 61},
	} {
		invalid := bookPost{server, identity.sign(tc.aud, tc.scope, tc.actor, tc.seconds), serviceCredential}
		invalid.request(t, parent, key, bookBody, 401, "USER_DELEGATION_INVALID")
	}
	changedCredential := bookPost{server, good, authorityCredential}
	changedCredential.request(t, parent, key, bookBody, 401, "SERVICE_AUTHENTICATION_FAILED")

	otherPermissions := identity.options
	otherPermissions.Callers = []record.OwnerQueryCaller{{ID: "core-api", Credentials: []string{serviceCredential},
		CreateAccountAllowed: true, ListBooksAllowed: true, ReadAllowed: true}}
	other := bookPost{h.serveBookHTTP(t, h.pool, otherPermissions), good, serviceCredential}
	other.request(t, parent, key, bookBody, 403, "CALLER_NOT_ALLOWED")
	if identity.calls.Load() != 0 || h.ids.Load() != 1000 {
		t.Fatal("rejected operation reached authority or allocated a Book")
	}
	identity.wrongScope.Store(true)
	post.request(t, parent, key, bookBody, 503, "AUTHORITY_UNAVAILABLE")
	identity.wrongScope.Store(false)
	identity.wrongRevision.Store(true)
	post.request(t, parent, key, bookBody, 503, "AUTHORITY_UNAVAILABLE")
	identity.wrongRevision.Store(false)
	h.unchanged(t)
	if h.ids.Load() != 1000 {
		t.Fatal("failed Member check allocated an ID")
	}

	post.request(t, "202", key, bookBody, 404, "RESOURCE_NOT_FOUND")
	legacy := strings.Replace(bookBody, "Asia/Seoul", legacyZone, 1)
	post.request(t, parent, key, legacy, 422, "REVIEW_TIMEZONE_INVALID")
	result := post.request(t, parent, key, bookBody, 201, "")
	if result["id"] != "1001" || h.count(t, "SELECT count(*) FROM trading_books WHERE id=1001 AND owner_member_id=$1 AND account_id=$2", owner, parentID) != 1 {
		t.Fatal("Book response or persisted owner is incorrect", result)
	}
	replay := post.request(t, parent, key, bookBody, 201, "")
	if replay["id"] != result["id"] || h.ids.Load() != 1001 {
		t.Fatal("Book replay used another ID")
	}
	post.request(t, parent, key, legacy, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT")

	h.exec(t, "UPDATE trading_books SET review_timezone=$1 WHERE id=1001", legacyZone)
	h.exec(t, "UPDATE trading_idempotency SET payload_fingerprint=$1 WHERE resource_id=1001", legacyFingerprint)
	if got := post.request(t, parent, key, legacy, 201, ""); got["id"] != "1001" || got["reviewTimezone"] != legacyZone {
		t.Fatal("Book wire changed retained timezone", got)
	}
	h.exec(t, "UPDATE trading_books SET status='ARCHIVED' WHERE id=1001")
	post.request(t, parent, key, legacy, 410, "RESOURCE_DELETED")
	h.exec(t, "DELETE FROM trading_books WHERE id=1001")
	post.request(t, parent, key, legacy, 500, "INTERNAL_ERROR")
	h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID)
	post.request(t, parent, key, bookBody, 410, "RESOURCE_DELETED")
	if identity.calls.Load() != 11 || h.ids.Load() != 1001 || h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 {
		t.Fatal("unexpected Book authority calls or persisted effects", identity.calls.Load())
	}
}

func TestBookHTTPUnknownCommitResponseAndSameKeyRetry(t *testing.T) {
	h := setup(t)
	identity := newHTTPIdentity(t)
	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	config := h.pool.Config()
	config.ConnConfig.Tracer = queryStart(func(_ *pgx.Conn, data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && h.ids.Load() == 1001 && fault.Load() == nil {
			fault.Store(wire.Arm(postgres.CommitResponseHidden, nil))
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, config)
	good := identity.sign(writeAudience, bookCreateScope, "core-api", 60)
	post := bookPost{h.serveBookHTTP(t, wire.Pool, identity.options), good, serviceCredential}
	parent, key := request().AccountID, request().Key
	result := post.request(t, parent, key, bookBody, 503, "CREATE_BOOK_OUTCOME_UNKNOWN")
	if result["message"] != "Book 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요." ||
		fault.Load() == nil || fault.Load().Tag() != "COMMIT" {
		t.Fatal("Book unknown response did not hide a committed transaction")
	}
	post.server = h.serveBookHTTP(t, h.pool, identity.options)
	result = post.request(t, parent, key, bookBody, 201, "")
	if result["id"] != "1001" || h.ids.Load() != 1001 || h.count(t, "SELECT count(*) FROM trading_books") != 3 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id=1001") != 1 || identity.calls.Load() != 2 {
		t.Fatal("Book HTTPS retry did not recover the committed ID")
	}
}
