package owneradmission_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	fixture "github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

// This signer and the TLS authority fixture exercise the Go capability. They are not the Core issuer/Main.
func accountListIdentity(t *testing.T, a *authorityFixture) (tradingrecord.OwnerQueryAdmissionOptions, func(string) string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("RSA fixture generation failed")
	}
	const issuer = "https://issuer.invalid/account-list"
	const issued int64 = 1794096000
	ca := x509.NewCertPool()
	ca.AddCert(a.server.Certificate())
	options := tradingrecord.OwnerQueryAdmissionOptions{
		Keys:    []tradingrecord.OwnerQueryVerificationKey{{Issuer: issuer, KID: "list-k1", Public: &key.PublicKey}},
		Callers: []tradingrecord.OwnerQueryCaller{{ID: "core-api", Credentials: []string{serviceCredential}, ListAccountsAllowed: true}},
		Now:     func() time.Time { return time.Unix(issued, 0) }, RequestTimeout: 3 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: a.server.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: ca,
		AuthorityCredential: func(context.Context) (string, error) { return coreCredential, nil }, AuthorityTimeout: time.Second, AuthorityConnections: 2,
	}
	sign := func(scope string) string {
		t.Helper()
		claims := jwt.MapClaims{"iss": issuer, "aud": "refinvest:trading-review:owner-query:v1", "sub": "9007199254740993",
			"act": map[string]string{"sub": "core-api"}, "scope": scope, "iat": issued, "nbf": issued, "exp": issued + 60, "jti": "list-test"}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "list-k1"
		compact, err := token.SignedString(key)
		if err != nil {
			t.Fatal("fixture signing failed")
		}
		return compact
	}
	return options, sign
}

func TestAccountListTLSCapabilityUsesAuthorityAndCurrentPostgresVisibility(t *testing.T) {
	a := newAuthority(t)
	o, sign := accountListIdentity(t, a)
	db := fixture.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Other.Exec(ctx, sql); err != nil {
			t.Fatal("fixture SQL failed", err)
		}
	}
	exec(`UPDATE trading_accounts SET created_at='2026-11-28T00:00:00Z',updated_at='2026-11-28T00:00:00Z';
INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at) VALUES
(801,9007199254740993,'BINANCE','archived','ARCHIVED',0,'2026-11-27','2026-11-27'),
(802,9007199254740993,'BINANCE','pending','DELETION_PENDING',1,'2026-11-27','2026-11-27'),
(803,9007199254740993,'BINANCE','tombstone','ACTIVE',0,'2026-11-27','2026-11-27');
INSERT INTO trading_deleted_resources VALUES(9007199254740993,'TRADING_ACCOUNT',803,1),
(9007199254740993,'TRADING_BOOK',9223372036854775807,2)`)
	handler, close, err := module.NewAccountListHTTP(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	compact := sign("trading-review:owner:accounts:list")
	path := "/internal/trading-review/v1/accounts"

	before := a.calls.Load()
	status, fields := httpRequest(t, server, compact, path)
	var items []map[string]json.RawMessage
	if status != 200 || len(fields) != 4 || string(fields["total"]) != "2" || json.Unmarshal(fields["items"], &items) != nil || len(items) != 2 ||
		string(items[0]["id"]) != `"9223372036854775806"` || string(items[1]["id"]) != `"801"` || string(items[1]["status"]) != `"ARCHIVED"` || a.calls.Load()-before != 1 {
		t.Fatal("verified list did not enforce owner/status/tombstone/count/order", status, fields)
	}
	trace := a.trace.Load()
	if trace == nil || trace.state != "vendor=value" || trace.baggage != "" || trace.parent == incomingTrace {
		t.Fatal("unsafe trace propagation")
	}

	for _, test := range []struct {
		token, path, code string
		status            int
		checks            int32
	}{
		{compact, path + "?page=2147483647&size=100", "", 200, 1},
		{compact, path + "?page=0&%70age=0", "INVALID_REQUEST", 400, 1},
		{sign("trading-review:owner:read"), path, "USER_DELEGATION_INVALID", 401, 0},
		{compact, path + "/" + accountID, "RESOURCE_NOT_FOUND", 404, 0},
	} {
		before := a.calls.Load()
		status, fields := httpRequest(t, server, test.token, test.path)
		if status != test.status || a.calls.Load()-before != test.checks {
			t.Fatal("route/auth/query priority failed", status)
		}
		if test.code != "" && string(fields["code"]) != `"`+test.code+`"` {
			t.Fatal("wrong error code")
		}
		if status == 200 && (string(fields["items"]) != "[]" || string(fields["total"]) != "2") {
			t.Fatal("beyond page lost count")
		}
	}

	a.deny.Store(true)
	if status, fields := httpRequest(t, server, compact, path); status != 403 || string(fields["code"]) != `"MEMBER_ACCESS_DENIED"` {
		t.Fatal("current authority denial ignored")
	}
	a.deny.Store(false)
	// A deletion commits during authority I/O; SQL must read the new Guard rather than cached admission data.
	hook := func() {
		if _, err := db.Other.Exec(ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
			t.Error("fixture Guard update failed")
		}
	}
	a.beforeReply.Store(&hook)
	status, fields = httpRequest(t, server, compact, path)
	a.beforeReply.Store(nil)
	if status != 200 || string(fields["total"]) != "1" || json.Unmarshal(fields["items"], &items) != nil || len(items) != 1 || string(items[0]["id"]) != `"801"` {
		t.Fatal("list ignored deletion committed during authority")
	}

	server.Close()
	close()
	if err := db.Pool.Ping(ctx); err != nil {
		t.Fatal("capability closed borrowed pool")
	}
	closed := httptest.NewTLSServer(handler)
	defer closed.Close()
	if status, _ := httpRequest(t, closed, compact, path); status != 503 {
		t.Fatal("closed capability admitted request")
	}
}

func TestAccountListAdmissionDefaultDenyAndCancellation(t *testing.T) {
	a := newAuthority(t)
	o, sign := accountListIdentity(t, a)
	db := fixture.Open(t)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	o.Callers[0].ListAccountsAllowed = false
	o.Callers[0].ReadAllowed = true
	list, close, err := module.NewAccountListAdmission(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	request := owneradmission.Request{ServiceCredential: serviceCredential, Delegation: sign("trading-review:owner:accounts:list"), ResourceID: "9007199254740994"}
	result, err := list.ListAccounts(context.Background(), request, owneradmission.AccountListQuery{Size: 20})
	if !errors.Is(err, owneradmission.ErrForbidden) || result.Total != 0 || a.calls.Load() != 0 {
		t.Fatal("read permission inherited by list")
	}

	o.Callers[0].ListAccountsAllowed = true
	list, closeAllowed, err := module.NewAccountListAdmission(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAllowed()
	ctx, cancel := context.WithCancel(context.Background())
	hook := func() { cancel() }
	a.beforeReply.Store(&hook)
	result, err = list.ListAccounts(ctx, request, owneradmission.AccountListQuery{Size: 20})
	a.beforeReply.Store(nil)
	if !errors.Is(err, context.Canceled) || result.Total != 0 || len(result.Items) != 0 {
		t.Fatal("cancelled authority request returned list")
	}

	// Missing a relation is a backend failure, never an empty success.
	if _, err := db.Other.Exec(context.Background(), `ALTER TABLE trading_accounts RENAME TO unavailable_accounts`); err != nil {
		t.Fatal("fixture failure setup failed")
	}
	result, err = list.ListAccounts(context.Background(), request, owneradmission.AccountListQuery{Size: 20})
	if !errors.Is(err, ownerquery.ErrUnavailable) || result.Total != 0 {
		t.Fatal("DB failure became empty success")
	}
}
