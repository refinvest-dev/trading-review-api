package accountcreate_test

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
	accountPOST        = "/internal/trading-review/v1/accounts"
	createAudience     = "refinvest:trading-review:account-book:v1"
	createScope        = "trading-review:owner:accounts:create"
	readAudience       = "refinvest:trading-review:owner-query:v1"
	inboundCredential  = "abcdefghijklmnopqrstuv0123456789ABCDEFGHIJK"
	outboundCredential = "bcdefghijklmnopqrstuvw0123456789ABCDEFGHIJK"
	traceParent        = "00-12345678901234567890123456789012-1234567890123456-01"
	postBody           = `{"venue":"BINANCE","displayName":"  원문 😀  "}`
)

type createHTTPFixture struct {
	options       record.OwnerQueryAdmissionOptions
	sign          func(audience, scope, actor string, ttl time.Duration) string
	calls         atomic.Int32
	wrongRevision atomic.Bool
	wrongAudience atomic.Bool
}

func httpIdentity(t *testing.T) *createHTTPFixture {
	t.Helper()
	a := &createHTTPFixture{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.calls.Add(1)
		var input struct{ Delegation, ExpectedActor, CheckID string }
		if r.Method != http.MethodPost || r.URL.Path != "/internal/trading-review/v1/delegations/check" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || r.Header.Get("Authorization") != "Bearer "+outboundCredential ||
			input.ExpectedActor != "core-api" || !strings.HasPrefix(r.Header.Get("Traceparent"), traceParent[:36]) ||
			r.Header.Get("Traceparent") == traceParent || r.Header.Get("Baggage") != "" {
			t.Error("incorrect authority request or trace")
			w.WriteHeader(400)
			return
		}
		parts := strings.Split(input.Delegation, ".")
		if len(parts) != 3 {
			t.Error("invalid token reached authority")
			w.WriteHeader(400)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]json.RawMessage
		if err != nil || json.Unmarshal(payload, &claims) != nil {
			t.Error("invalid signed claims")
			w.WriteHeader(400)
			return
		}
		sum := sha256.Sum256([]byte(input.Delegation))
		reply := map[string]any{
			"active": true, "checkId": input.CheckID, "tokenSha256": hex.EncodeToString(sum[:]),
			"checkedAt": metadata.Format(time.RFC3339Nano), "actor": input.ExpectedActor, "policyRevision": "1",
		}
		for _, field := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[field] = claims[field]
		}
		if a.wrongRevision.Load() {
			reply["policyRevision"] = "2"
		}
		if a.wrongAudience.Load() {
			reply["aud"] = readAudience
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(server.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://issuer.invalid/account-create"
	ca := x509.NewCertPool()
	ca.AddCert(server.Certificate())
	a.options = record.OwnerQueryAdmissionOptions{
		Keys:    []record.OwnerQueryVerificationKey{{Issuer: issuer, KID: "acct-test", Public: &key.PublicKey}},
		Callers: []record.OwnerQueryCaller{{ID: "core-api", Credentials: []string{inboundCredential}, CreateAccountAllowed: true}},
		Now:     func() time.Time { return metadata }, RequestTimeout: 4 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: server.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: ca,
		AuthorityCredential: func(context.Context) (string, error) { return outboundCredential, nil },
		AuthorityTimeout:    time.Second, AuthorityConnections: 2,
	}
	a.sign = func(aud, scope, actor string, ttl time.Duration) string {
		t.Helper()
		issued := metadata.Unix()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer, "aud": aud, "sub": "9007199254740993", "act": map[string]string{"sub": actor},
			"scope": scope, "iat": issued, "nbf": issued, "exp": issued + int64(ttl.Seconds()), "jti": "account-http-fixture",
		})
		token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "acct-test"
		compact, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return compact
	}
	return a
}

func serveCreate(t *testing.T, h *harness, a *createHTTPFixture, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	module, err := record.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("create HTTP cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	handler, closeCapability, err := module.NewAccountCreateHTTP(runner, a.options, func(context.Context) (int64, error) { return h.ids.Add(1), nil })
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); closeCapability() })
	return server
}

func createPOST(t *testing.T, server *httptest.Server, token, body, credential string) (int, map[string]any) {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, server.URL+accountPOST, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+credential)
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Idempotency-Key", "same-http-key")
	r.Header.Set("Content-Type", "application/json; charset=UTF-8")
	r.Header.Set("Traceparent", traceParent)
	r.Header.Set("Baggage", "ignore=this")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	response, err := server.Client().Do(r)
	if err != nil {
		t.Fatal("TLS request failed", err)
	}
	defer response.Body.Close()
	var data map[string]any
	if json.NewDecoder(response.Body).Decode(&data) != nil ||
		response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("WWW-Authenticate") != "" ||
		(response.StatusCode != 201 && (len(data) != 4 || data["traceId"] != traceParent[3:35])) {
		t.Fatal("incorrect internal HTTP envelope")
	}
	return response.StatusCode, data
}

func TestAccountCreateHTTPAdmissionAndStoredReplay(t *testing.T) {
	h := setup(t)
	a := httpIdentity(t)
	server := serveCreate(t, h, a, h.pool)
	good := a.sign(createAudience, createScope, "core-api", 60*time.Second)
	for _, test := range []struct {
		aud, scope, actor string
		ttl               time.Duration
	}{
		{readAudience, createScope, "core-api", 60},
		{createAudience, "trading-review:owner:read", "core-api", 60},
		{createAudience, "trading-review:owner:accounts:list", "core-api", 60},
		{createAudience, "trading-review:owner:books:list", "core-api", 60},
		{createAudience, "trading-review:owner:create", "core-api", 60},
		{createAudience, createScope, "gateway", 60},
		{createAudience, createScope, "core-api", 61},
	} {
		token := a.sign(test.aud, test.scope, test.actor, test.ttl*time.Second)
		status, data := createPOST(t, server, token, postBody, inboundCredential)
		if status != 401 || data["code"] != "USER_DELEGATION_INVALID" || a.calls.Load() != 0 {
			t.Fatal("mismatched profile crossed the authority gate", status, data)
		}
	}
	if status, data := createPOST(t, server, good, postBody, outboundCredential); status != 401 || data["code"] != "SERVICE_AUTHENTICATION_FAILED" || a.calls.Load() != 0 {
		t.Fatal("reciprocal secret authorized ingress", status, data)
	}
	a.options.Callers[0].CreateAccountAllowed = false
	a.options.Callers[0].ReadAllowed = true
	readOnly := serveCreate(t, h, a, h.pool)
	if status, data := createPOST(t, readOnly, good, postBody, inboundCredential); status != 403 || data["code"] != "CALLER_NOT_ALLOWED" || a.calls.Load() != 0 {
		t.Fatal("read-only credential authorized writes", status, data)
	}

	a.wrongAudience.Store(true)
	if status, data := createPOST(t, server, good, postBody, inboundCredential); status != 503 || data["code"] != "AUTHORITY_UNAVAILABLE" {
		t.Fatal("wrong authority audience accepted", status, data)
	}
	a.wrongAudience.Store(false)
	a.wrongRevision.Store(true)
	if status, data := createPOST(t, server, good, postBody, inboundCredential); status != 503 || data["code"] != "AUTHORITY_UNAVAILABLE" || h.ids.Load() != 1000 {
		t.Fatal("authority revision was not checked in the DB", status, data)
	}
	a.wrongRevision.Store(false)
	h.assertEmpty(t)

	status, data := createPOST(t, server, good, postBody, inboundCredential)
	if status != 201 || len(data) != 5 || data["id"] != "1001" || data["displayName"] != "  원문 😀  " || data["status"] != "ACTIVE" ||
		data["createdAt"] != metadata.Format(time.RFC3339Nano) {
		t.Fatal("wrong create result", status, data)
	}
	if h.count(t, "SELECT count(*) FROM trading_accounts WHERE id=1001 AND owner_member_id=$1", owner) != 1 {
		t.Fatal("header forged an owner")
	}
	h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=1001")
	if status, data := createPOST(t, server, good, postBody, inboundCredential); status != 201 || data["id"] != "1001" || data["status"] != "ARCHIVED" || h.ids.Load() != 1001 {
		t.Fatal("replay did not return current metadata", status, data)
	}
	changed := `{"venue":"BINANCE","displayName":"different"}`
	if status, data := createPOST(t, server, good, changed, inboundCredential); status != 409 || data["code"] != "IDEMPOTENCY_PAYLOAD_CONFLICT" {
		t.Fatal("same key accepted a different body", status, data)
	}
	h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',1001,1)", owner)
	if status, data := createPOST(t, server, good, changed, inboundCredential); status != 410 || data["code"] != "RESOURCE_DELETED" {
		t.Fatal("deleted replay did not take precedence", status, data)
	}
	h.exec(t, "DELETE FROM trading_deleted_resources WHERE target_id=1001; DELETE FROM trading_accounts WHERE id=1001")
	if status, data := createPOST(t, server, good, postBody, inboundCredential); status != 500 || data["code"] != "INTERNAL_ERROR" {
		t.Fatal("broken mapping did not produce safe 500", status, data)
	}
	if a.calls.Load() != 7 {
		t.Fatal("authority did not run once per admitted request", a.calls.Load())
	}
}

func TestAccountCreateHTTPCommitResponseLossReturns503AndReplays(t *testing.T) {
	h := setup(t)
	a := httpIdentity(t)
	var wire *postgres.CommitWire
	var failed atomic.Pointer[postgres.CommitFaultConn]
	config := h.pool.Config()
	config.ConnConfig.Tracer = queryStart(func(_ *pgx.Conn, data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && h.ids.Load() == 1001 && failed.Load() == nil {
			failed.Store(wire.Arm(postgres.CommitResponseHidden, nil))
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, config)
	server := serveCreate(t, h, a, wire.Pool)
	token := a.sign(createAudience, createScope, "core-api", 60*time.Second)
	status, body := createPOST(t, server, token, postBody, inboundCredential)
	conn := failed.Load()
	if status != 503 || body["code"] != "CREATE_ACCOUNT_OUTCOME_UNKNOWN" || body["retryable"] != true ||
		body["message"] != "계정 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요." ||
		conn == nil || !conn.Triggered() || conn.Tag() != "COMMIT" {
		t.Fatal("real commit uncertainty lost its HTTP disposition", status, body)
	}
	recoveredServer := serveCreate(t, h, a, h.pool)
	status, body = createPOST(t, recoveredServer, token, postBody, inboundCredential)
	if status != 201 || body["id"] != "1001" || h.ids.Load() != 1001 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id=1001") != 1 {
		t.Fatal("same HTTP request did not recover the committed account", status, body)
	}
}
