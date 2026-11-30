package bootstrap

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
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

func TestOwnerRuntimeSelectionAndCallerFieldsStayStrict(t *testing.T) {
	original := ownerMaterial(t)
	for _, mode := range []struct{ metadata, list, books bool }{
		{true, false, false}, {false, true, false}, {true, true, false}, {false, false, true}, {true, true, true},
	} {
		fields := make(map[string]any)
		for key, value := range original {
			fields[key] = value
		}
		fields["metadataEnabled"], fields["accountListEnabled"], fields["bookListEnabled"] = mode.metadata, mode.list, mode.books
		fields["callers"] = []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": mode.metadata, "listAccountsAllowed": mode.list, "listBooksAllowed": mode.books}}
		raw, _ := json.Marshal(fields)
		decoded, err := decodeOwnerRuntime(raw, 10*time.Second)
		if err != nil || decoded.metadataEnabled != mode.metadata || decoded.accountListEnabled != mode.list || decoded.admission.Callers[0].ListAccountsAllowed != mode.list ||
			decoded.bookListEnabled != mode.books || decoded.admission.Callers[0].ListBooksAllowed != mode.books {
			t.Fatal("selection or permission lost", err)
		}
	}
	raw, _ := json.Marshal(original)
	legacy, err := decodeOwnerRuntime(raw, 10*time.Second)
	if err != nil || !legacy.metadataEnabled || legacy.accountListEnabled || legacy.admission.Callers[0].ListAccountsAllowed ||
		legacy.bookListEnabled || legacy.admission.Callers[0].ListBooksAllowed {
		t.Fatal("legacy file implicitly enabled list")
	}

	for name, change := range map[string]func(map[string]any){
		"empty selection":       func(v map[string]any) { v["metadataEnabled"] = false; v["accountListEnabled"] = false },
		"null selection":        func(v map[string]any) { v["accountListEnabled"] = nil },
		"string selection":      func(v map[string]any) { v["metadataEnabled"] = "true" },
		"null book selection":   func(v map[string]any) { v["bookListEnabled"] = nil },
		"string book selection": func(v map[string]any) { v["bookListEnabled"] = "true" },
		"null book permission": func(v map[string]any) {
			v["callers"] = []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": true, "listBooksAllowed": nil}}
		},
		"string book permission": func(v map[string]any) {
			v["callers"] = []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": true, "listBooksAllowed": "true"}}
		},
		"unknown": func(v map[string]any) { v["listEnabled"] = true },
		"null permission": func(v map[string]any) {
			v["callers"] = []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": true, "listAccountsAllowed": nil}}
		},
		"string permission": func(v map[string]any) {
			v["callers"] = []any{map[string]any{"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": true, "listAccountsAllowed": "true"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			copy := make(map[string]any)
			for key, value := range original {
				copy[key] = value
			}
			change(copy)
			raw, _ := json.Marshal(copy)
			if _, err := decodeOwnerRuntime(raw, 10*time.Second); !errors.Is(err, errOwnerRuntime) {
				t.Fatal("invalid selection accepted")
			}
		})
	}
}

type listRuntimeFixture struct {
	material map[string]any
	sign     func(string) string
	calls    atomic.Int32
	entered  chan struct{}
	release  chan struct{}
	block    atomic.Bool
}

func newListRuntimeFixture(t *testing.T) *listRuntimeFixture {
	t.Helper()
	f := &listRuntimeFixture{material: ownerMaterial(t), entered: make(chan struct{}, 1), release: make(chan struct{})}
	// httptest can choose either loopback family. Pin both names rather than disabling hostname verification.
	privateBlock, _ := pem.Decode([]byte(f.material["tlsPrivateKey"].(string)))
	serverKey, err := x509.ParsePKCS1PrivateKey(privateBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	certificateBlock, _ := pem.Decode([]byte(f.material["tlsCertificate"].(string)))
	template, err := x509.ParseCertificate(certificateBlock.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	template.IPAddresses = append(template.IPAddresses, net.ParseIP("::1"))
	der, err := x509.CreateCertificate(rand.Reader, template, template, &serverKey.PublicKey, serverKey)
	if err != nil {
		t.Fatal(err)
	}
	certificatePEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	f.material["tlsCertificate"], f.material["authorityRootCAs"] = certificatePEM, certificatePEM
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	f.material["keys"] = []any{map[string]any{"issuer": "https://fixture.invalid/delegation", "kid": "fixture-key", "publicKey": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))}}
	f.sign = func(scope string) string {
		t.Helper()
		now := time.Now().Unix()
		audience := "refinvest:trading-review:owner-query:v1"
		if scope == accountCreateRuntimeScope || scope == bookCreateRuntimeScope {
			audience = "refinvest:trading-review:account-book:v1"
		}
		claims := jwt.MapClaims{"iss": "https://fixture.invalid/delegation", "aud": audience, "sub": "9007199254740993",
			"act": map[string]string{"sub": "core-api"}, "scope": scope, "iat": now, "nbf": now, "exp": now + 60, "jti": "list-runtime-fixture"}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["typ"], token.Header["kid"] = "refinvest-user-delegation+jwt", "fixture-key"
		compact, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return compact
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		var request struct{ Delegation, ExpectedActor, CheckID string }
		if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("B", 43) || json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid authority request")
			w.WriteHeader(400)
			return
		}
		parts := strings.Split(request.Delegation, ".")
		if len(parts) != 3 {
			t.Error("invalid token at fixture")
			w.WriteHeader(400)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]json.RawMessage
		if err != nil || json.Unmarshal(payload, &claims) != nil {
			t.Error("invalid claims")
			w.WriteHeader(400)
			return
		}
		sum := sha256.Sum256([]byte(request.Delegation))
		reply := map[string]any{"active": true, "checkId": request.CheckID, "tokenSha256": hex.EncodeToString(sum[:]), "checkedAt": time.Now().UTC().Format(time.RFC3339Nano), "actor": request.ExpectedActor, "policyRevision": "1"}
		for _, field := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[field] = claims[field]
		}
		if f.block.Load() {
			select {
			case f.entered <- struct{}{}:
			default:
			}
			select {
			case <-f.release:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply)
	}))
	certificate, err := tls.X509KeyPair([]byte(f.material["tlsCertificate"].(string)), []byte(f.material["tlsPrivateKey"].(string)))
	if err != nil {
		t.Fatal(err)
	}
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	server.StartTLS()
	t.Cleanup(server.Close)
	f.material["authorityEndpoint"] = server.URL + "/internal/trading-review/v1/delegations/check"
	return f
}

type listRuntimeMode struct {
	accountCreate, createPermission          bool
	bookCreate, bookCreatePermission         bool
	metadata, accountList, accountPermission bool
	bookList, bookPermission                 bool
	maxInFlight                              int
}

func (f *listRuntimeFixture) config(t *testing.T, mode listRuntimeMode) config.Config {
	t.Helper()
	db := accountbook.Open(t)
	// pgx Config.ConnString preserves the original DSN, not runtime parameter edits.
	// Carry the disposable fixture schema explicitly when Main creates its own pool.
	dsn, err := url.Parse(db.Pool.Config().ConnString())
	if err != nil {
		t.Fatal("invalid fixture DSN")
	}
	query := dsn.Query()
	query.Set("search_path", db.Pool.Config().ConnConfig.RuntimeParams["search_path"])
	dsn.RawQuery = query.Encode()
	cfg, err := config.Load(config.API, func(key string) (string, bool) {
		if key == "TRADING_REVIEW_DATABASE_URL" {
			return dsn.String(), true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Address = "127.0.0.1:0"
	cfg.APIMode = config.OwnerQuery
	values := make(map[string]any)
	for key, value := range f.material {
		values[key] = value
	}
	values["metadataEnabled"], values["accountListEnabled"], values["bookListEnabled"] = mode.metadata, mode.accountList, mode.bookList
	values["callers"] = []any{map[string]any{
		"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": mode.metadata,
		"listAccountsAllowed": mode.accountPermission, "listBooksAllowed": mode.bookPermission, "createAccountAllowed": mode.createPermission,
		"createBookAllowed": mode.bookCreatePermission,
	}}
	if mode.accountCreate {
		values["accountCreateEnabled"] = true
	}
	if mode.bookCreate {
		values["bookCreateEnabled"] = true
	}
	if mode.accountCreate || mode.bookCreate {
		values["snowflakeNode"] = 23
		values["snowflakeTimeout"] = "1s"
	}
	if mode.maxInFlight > 0 {
		values["maxInFlight"] = mode.maxInFlight
	}
	cfg.OwnerQueryFile = ownerFile(t, values)
	return cfg
}

func listRuntimeRequest(path, token string) *http.Request {
	r := httptest.NewRequest("GET", "https://go.invalid"+path, nil)
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	return r
}

func TestMainCompositionSelectsListAndMetadataIndependently(t *testing.T) {
	f := newListRuntimeFixture(t)
	for _, mode := range []struct {
		name                   string
		metadata, list, permit bool
	}{
		{"metadata", true, false, false}, {"list only", false, true, true}, {"both", true, true, true}, {"list permission absent", false, true, false},
	} {
		t.Run(mode.name, func(t *testing.T) {
			cfg := f.config(t, listRuntimeMode{metadata: mode.metadata, accountList: mode.list, accountPermission: mode.permit})
			r, err := open(testStartup(t), cfg, logging.New(io.Discard, slog.LevelInfo, config.API))
			if err != nil {
				t.Fatal(err)
			}
			defer r.closeResources()
			w := httptest.NewRecorder()
			before := f.calls.Load()
			r.handler.ServeHTTP(w, listRuntimeRequest("/internal/trading-review/v1/accounts", f.sign("trading-review:owner:accounts:list")))
			want := 404
			if mode.list {
				want = 403
				if mode.permit {
					want = 200
				}
			}
			if w.Code != want {
				t.Fatal("wrong list route/permission", w.Code, w.Body.String())
			}
			if want == 200 {
				var page struct {
					Items      []struct{ ID string }
					Total      int64
					Page, Size int
				}
				if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "9223372036854775806" || page.Size != 20 || f.calls.Load()-before != 1 {
					t.Fatal("Main composition lost owner or current PG page")
				}
			} else if f.calls.Load() != before {
				t.Fatal("inactive/denied operation called authority")
			}

			w = httptest.NewRecorder()
			r.handler.ServeHTTP(w, listRuntimeRequest("/internal/trading-review/v1/accounts/9223372036854775806", f.sign("trading-review:owner:read")))
			want = 404
			if mode.metadata {
				want = 200
			}
			if w.Code != want {
				t.Fatal("metadata selection inherited from list", w.Code)
			}
		})
	}
}

const bookRuntimePath = "/internal/trading-review/v1/accounts/9223372036854775806/books"
const bookRuntimeScope = "trading-review:owner:books:list"

func TestMainCompositionSelectsBookListAndRequiresItsOwnPermission(t *testing.T) {
	f := newListRuntimeFixture(t)
	for _, test := range []struct {
		name   string
		mode   listRuntimeMode
		status int
	}{
		{"Book only", listRuntimeMode{bookList: true, bookPermission: true}, 200},
		{"combined", listRuntimeMode{metadata: true, accountList: true, accountPermission: true, bookList: true, bookPermission: true}, 200},
		{"other permissions only", listRuntimeMode{metadata: true, accountList: true, accountPermission: true, bookList: true}, 403},
		{"unselected", listRuntimeMode{metadata: true}, 404},
		{"permission without route", listRuntimeMode{metadata: true, bookPermission: true}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := open(testStartup(t), f.config(t, test.mode), logging.New(io.Discard, slog.LevelInfo, config.API))
			if test.status == 0 {
				if r != nil || !errors.Is(err, errOwnerRuntime) {
					t.Fatal("Book permission without a route must fail startup")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer r.closeResources()

			read := func(path, scope string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				r.handler.ServeHTTP(w, listRuntimeRequest(path, f.sign(scope)))
				return w
			}
			before := f.calls.Load()
			w := read(bookRuntimePath, bookRuntimeScope)
			if w.Code != test.status {
				t.Fatalf("Book status %d, want %d: %s", w.Code, test.status, w.Body.String())
			}
			if w.Code == 200 {
				var page struct {
					Items []struct{ ID, TradingAccountID string }
					Total int64
				}
				if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 ||
					page.Items[0].ID != "9223372036854775807" || page.Items[0].TradingAccountID != "9223372036854775806" ||
					f.calls.Load() != before+1 {
					t.Fatal("Book route did not return the verified owner's database page")
				}
				before++
				if w := read(bookRuntimePath, "trading-review:owner:accounts:list"); w.Code == 200 {
					t.Fatal("Account list delegation worked on the Book list")
				}
			}
			if f.calls.Load() != before {
				t.Fatal("inactive or denied operation called authority")
			}
			for _, operation := range []struct {
				path, scope string
				selected    bool
			}{
				{"/internal/trading-review/v1/accounts", "trading-review:owner:accounts:list", test.mode.accountList},
				{"/internal/trading-review/v1/books/9223372036854775807", "trading-review:owner:read", test.mode.metadata},
			} {
				want := 404
				if operation.selected {
					want = 200
				}
				if w := read(operation.path, operation.scope); w.Code != want {
					t.Fatalf("%s: status %d, want %d", operation.path, w.Code, want)
				}
			}
		})
	}
}

func TestListRuntimeTLSDrainKeepsAuthorityAndPoolUntilHandlerJoin(t *testing.T) {
	t.Run("Account", func(t *testing.T) { exerciseListRuntimeTLSDrain(t, false) })
	t.Run("Book", func(t *testing.T) { exerciseListRuntimeTLSDrain(t, true) })
}

func exerciseListRuntimeTLSDrain(t *testing.T, books bool) {
	t.Helper()
	f := newListRuntimeFixture(t)
	path, scope := "/internal/trading-review/v1/accounts", "trading-review:owner:accounts:list"
	mode := listRuntimeMode{accountList: true, accountPermission: true, maxInFlight: 1}
	if books {
		path, scope = bookRuntimePath, bookRuntimeScope
		mode.bookList, mode.bookPermission = true, true
	}
	cfg := f.config(t, mode)
	f.block.Store(true)
	listenerConfig := net.ListenConfig{}
	r, listener, err := prepareRuntime(context.Background(), cfg, logging.New(io.Discard, slog.LevelInfo, config.API), open, listenerConfig.Listen)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.serve(ctx, listener) }()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(f.material["tlsCertificate"].(string)))
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 4 * time.Second}
	response := make(chan error, 1)
	compact := f.sign(scope)
	go func() {
		defer close(response)
		request, _ := http.NewRequest("GET", "https://"+listener.Addr().String()+path, nil)
		request.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
		request.Header.Set("X-RefInvest-User-Delegation", compact)
		reply, err := client.Do(request)
		if err == nil {
			_, err = io.Copy(io.Discard, reply.Body)
			reply.Body.Close()
			if reply.StatusCode != 200 {
				err = errors.New("list failed")
			}
		}
		response <- err
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-f.release:
		default:
			close(f.release)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("runtime did not join")
		}
		select {
		case <-response:
		case <-time.After(5 * time.Second):
			t.Error("client did not join")
		}
	})
	select {
	case <-f.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("authority did not receive list")
	}
	if books {
		w := httptest.NewRecorder()
		r.handler.ServeHTTP(w, listRuntimeRequest("/internal/trading-review/v1/accounts", f.sign("trading-review:owner:accounts:list")))
		if w.Code != 503 || f.calls.Load() != 1 {
			t.Fatal("Book and Account requests did not share the same admission window")
		}
	}
	cancel()
	select {
	case <-done:
		t.Fatal("runtime closed while authority was pending")
	case <-time.After(30 * time.Millisecond):
	}
	if r.pool.Stat().TotalConns() == 0 {
		t.Fatal("pool closed before list handler")
	}
	close(f.release)
	if err := <-response; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// Keep the completion signal readable by cleanup as well.
	close(done)
	if r.pool.Stat().TotalConns() != 0 || !r.draining.Load() {
		t.Fatal("resources did not close after list join")
	}
}
