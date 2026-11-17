package memberauthority_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/authority"
)

//go:embed testdata/authority-cases.json
var fixtureData []byte

type fixtures struct {
	SignatureValidationPerformed bool               `json:"signatureValidationPerformed"`
	Expected                     authority.Expected `json:"expected"`
	Active                       map[string]any     `json:"active"`
	Inactive                     map[string]any     `json:"inactive"`
}

func load(t *testing.T) fixtures {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(string(fixtureData)))
	decoder.UseNumber()
	var result fixtures
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.SignatureValidationPerformed {
		t.Fatal("fixture must not claim JWT validation")
	}

	return result
}

type harness struct {
	mu          sync.Mutex
	fixture     fixtures
	active      bool
	revision    string
	credentials map[string]bool
	ids         []string
	calls       atomic.Int32
	mutate      func(map[string]any) []byte
	headers     func(http.Header)
	serve       func(http.ResponseWriter, *http.Request)
	server      *httptest.Server
}

func secret(t *testing.T) string {
	t.Helper()
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		t.Fatal(err)
	}

	return base64.RawURLEncoding.EncodeToString(value[:])
}

func start(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func setup(t *testing.T) (*harness, string) {
	t.Helper()
	credential := secret(t)
	h := &harness{
		fixture:     load(t),
		active:      true,
		revision:    "1",
		credentials: map[string]bool{credential: true},
	}
	h.server = start(t, h.handle)
	return h, credential
}

func (h *harness) handle(w http.ResponseWriter, r *http.Request) {
	h.calls.Add(1)
	if r.Method != http.MethodPost || r.URL.Path != authority.Path {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	h.mu.Lock()
	allowed := h.credentials[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	override := h.serve
	h.mu.Unlock()
	if !allowed {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	if override != nil {
		override(w, r)
		return
	}

	if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Cache-Control") != "no-store" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	var request struct {
		Delegation string `json:"delegation"`
		Actor      string `json:"expectedActor"`
		CheckID    string `json:"checkId"`
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// Synthetic token lookup models a Core decision. No JWT signature/member DB is implemented here.
	h.mu.Lock()
	defer h.mu.Unlock()

	active := h.active && request.Delegation == h.fixture.Expected.Delegation && request.Actor == h.fixture.Expected.Actor
	base := h.fixture.Inactive
	if active {
		base = h.fixture.Active
	}

	reply := make(map[string]any, len(base))

	for key, value := range base {
		reply[key] = value
	}

	reply["checkId"] = request.CheckID
	hash := sha256.Sum256([]byte(request.Delegation))
	reply["tokenSha256"] = hex.EncodeToString(hash[:])
	if active {
		reply["policyRevision"] = h.revision
	}

	h.ids = append(h.ids, request.CheckID)
	var body []byte
	if h.mutate != nil {
		body = h.mutate(reply)
	} else {
		body, _ = json.Marshal(reply)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.headers != nil {
		h.headers(w.Header())
	}

	_, _ = w.Write(body)
}

func client(
	t *testing.T,
	h *harness,
	provider func(context.Context) (string, error),
	timeout time.Duration,
) *authority.Client {
	t.Helper()
	value, err := authority.New(authority.Options{
		Endpoint:   h.server.URL + authority.Path,
		Transport:  h.server.Client().Transport.(*http.Transport),
		Credential: provider,
		Timeout:    timeout,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(value.Close)
	return value
}

func fixed(value string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return value, nil }
}

func TestFreshCheckNeverReusesPriorAllowOrDeny(t *testing.T) {
	h, key := setup(t)
	c := client(t, h, fixed(key), time.Second)
	decision, err := c.Check(context.Background(), h.fixture.Expected)
	if err != nil || decision.MemberID != h.fixture.Expected.Subject {
		t.Fatalf("initial allow: %v", err)
	}

	h.mu.Lock()
	h.active = false
	h.mu.Unlock()
	decision, err = c.Check(context.Background(), h.fixture.Expected)
	if !errors.Is(err, authority.ErrDenied) || decision.MemberID != "" {
		t.Fatal("prior allow bypassed new inactive decision")
	}

	h.mu.Lock()
	h.active = true
	h.revision = "2"
	h.mu.Unlock()
	decision, err = c.Check(context.Background(), h.fixture.Expected)
	if err != nil || decision.PolicyRevision != "2" {
		t.Fatal("prior deny hid current authority state")
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.calls.Load() != 3 || len(h.ids) != 3 || h.ids[0] == h.ids[1] || h.ids[1] == h.ids[2] {
		t.Fatal("each probe needs a fresh TLS request and nonce")
	}
}

func TestActiveResponseMustMatchEveryRequestBinding(t *testing.T) {
	h, key := setup(t)
	c := client(t, h, fixed(key), time.Second)

	for _, field := range []string{"checkId", "tokenSha256", "sub", "actor", "iss", "aud", "scope", "jti", "exp", "policyRevision"} {
		t.Run(field, func(t *testing.T) {
			h.mu.Lock()
			h.mutate = func(reply map[string]any) []byte {
				if field == "exp" {
					reply[field] = json.Number("1")
				} else {
					reply[field] = "substituted"
				}

				body, _ := json.Marshal(reply)
				return body
			}
			h.mu.Unlock()
			decision, err := c.Check(context.Background(), h.fixture.Expected)
			if !errors.Is(err, authority.ErrUnavailable) || decision.MemberID != "" {
				t.Fatal("substituted authority data accepted")
			}
		})
	}
}

func TestMalformedRepliesNeverBecomeAuthorityDecisions(t *testing.T) {
	h, key := setup(t)
	c := client(t, h, fixed(key), time.Second)
	cases := []struct {
		name   string
		change func(map[string]any) []byte
	}{
		{"duplicate active", func(reply map[string]any) []byte {
			body, _ := json.Marshal(reply)
			return []byte(strings.Replace(string(body), `"active":true`, `"active":true,"active":false`, 1))
		}},
		{"case variant", func(reply map[string]any) []byte {
			reply["Active"] = reply["active"]
			delete(reply, "active")
			body, _ := json.Marshal(reply)
			return body
		}},
		{"unknown field", func(reply map[string]any) []byte {
			reply["role"] = "ADMIN"
			body, _ := json.Marshal(reply)
			return body
		}},
		{"missing active", func(reply map[string]any) []byte {
			delete(reply, "active")
			body, _ := json.Marshal(reply)
			return body
		}},
		{
			"null active",
			func(reply map[string]any) []byte {
				reply["active"] = nil
				body, _ := json.Marshal(reply)
				return body
			},
		},
		{"extra JSON", func(reply map[string]any) []byte {
			body, _ := json.Marshal(reply)
			return append(body, []byte(` {"active":true}`)...)
		}},
		{
			"body limit",
			func(map[string]any) []byte { return []byte(strings.Repeat("x", authority.MaxReplyBytes+1)) },
		},
		{"invalid date", func(reply map[string]any) []byte {
			reply["checkedAt"] = "not-a-date"
			body, _ := json.Marshal(reply)
			return body
		}},
		{"inactive identity leak", func(reply map[string]any) []byte {
			reply["active"] = false
			body, _ := json.Marshal(reply)
			return body
		}},
		{"inactive null identity", func(reply map[string]any) []byte {
			copy := map[string]any{
				"active":      false,
				"checkId":     reply["checkId"],
				"tokenSha256": reply["tokenSha256"],
				"checkedAt":   reply["checkedAt"],
				"sub":         nil,
			}
			body, _ := json.Marshal(copy)
			return body
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.mu.Lock()
			h.mutate = tc.change
			h.mu.Unlock()
			decision, err := c.Check(context.Background(), h.fixture.Expected)
			if !errors.Is(err, authority.ErrUnavailable) || decision.MemberID != "" {
				t.Fatal("invalid reply accepted")
			}
		})
	}
}

func TestServiceCredentialRotationAndAuthorityFailureStayClosed(t *testing.T) {
	h, old := setup(t)
	next := secret(t)
	var current atomic.Value
	current.Store(old)
	c := client(t, h, func(context.Context) (string, error) { return current.Load().(string), nil }, time.Second)
	if _, err := c.Check(context.Background(), h.fixture.Expected); err != nil {
		t.Fatal(err)
	}

	h.mu.Lock()
	h.credentials[next] = true
	h.mu.Unlock()
	current.Store(next)
	if _, err := c.Check(context.Background(), h.fixture.Expected); err != nil {
		t.Fatal("new credential did not work during overlap")
	}

	h.mu.Lock()
	delete(h.credentials, old)
	h.mu.Unlock()
	if _, err := c.Check(context.Background(), h.fixture.Expected); err != nil {
		t.Fatal("rotation changed actor binding")
	}

	current.Store(old)
	if decision, err := c.Check(context.Background(), h.fixture.Expected); !errors.Is(err, authority.ErrUnavailable) ||
		decision.MemberID != "" {
		t.Fatal("revoked service credential allowed a query")
	}

	current.Store(next)
	h.mu.Lock()
	h.serve = func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	h.mu.Unlock()
	calls := h.calls.Load()
	if decision, err := c.Check(context.Background(), h.fixture.Expected); !errors.Is(err, authority.ErrUnavailable) ||
		decision.MemberID != "" {
		t.Fatal("authority outage reused cached allow")
	}

	if h.calls.Load() != calls+1 {
		t.Fatal("unexpected application retry")
	}
}

func TestRedirectCannotForwardCredentialsOrDelegation(t *testing.T) {
	h, key := setup(t)
	var leaked atomic.Int32
	other := start(t, func(w http.ResponseWriter, r *http.Request) {
		leaked.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	h.mu.Lock()
	h.serve = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", other.URL+authority.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	h.mu.Unlock()
	transport := h.server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.RootCAs = transport.TLSClientConfig.RootCAs.Clone()
	transport.TLSClientConfig.RootCAs.AddCert(other.Certificate())
	c, err := authority.New(authority.Options{
		Endpoint:   h.server.URL + authority.Path,
		Transport:  transport,
		Credential: fixed(key),
		Timeout:    time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(c.Close)
	if decision, err := c.Check(context.Background(), h.fixture.Expected); !errors.Is(err, authority.ErrUnavailable) ||
		decision.MemberID != "" {
		t.Fatal("redirect accepted")
	}

	if leaked.Load() != 0 {
		t.Fatal("redirect leaked credential or delegation body")
	}
}

func TestCallerProxyIsNotUsedForAuthorityCredentials(t *testing.T) {
	h, key := setup(t)
	var proxied atomic.Int32
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer trap.Close()

	proxyURL, err := url.Parse(trap.URL)
	if err != nil {
		t.Fatal(err)
	}

	transport := h.server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = func(*http.Request) (*url.URL, error) { return proxyURL, nil }
	c, err := authority.New(authority.Options{
		Endpoint:   h.server.URL + authority.Path,
		Transport:  transport,
		Credential: fixed(key),
		Timeout:    time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(c.Close)
	if _, err = c.Check(context.Background(), h.fixture.Expected); err != nil {
		t.Fatal(err)
	}

	if proxied.Load() != 0 {
		t.Fatal("authority credential went through caller proxy")
	}
}

func TestTLSFailureAndSecretGetterFailureExposeNoSecrets(t *testing.T) {
	h, key := setup(t)
	c, err := authority.New(authority.Options{
		Endpoint:   h.server.URL + authority.Path,
		Credential: fixed(key),
		Timeout:    time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	_, err = c.Check(context.Background(), h.fixture.Expected)
	if !errors.Is(err, authority.ErrUnavailable) ||
		strings.Contains(err.Error(), key) ||
		strings.Contains(err.Error(), h.server.URL) ||
		strings.Contains(err.Error(), h.fixture.Expected.Delegation) {
		t.Fatal("TLS failure exposed secrets or accepted an untrusted certificate")
	}

	failed := client(t, h, func(context.Context) (string, error) { return "", errors.New("private-secret-marker") }, time.Second)
	_, err = failed.Check(context.Background(), h.fixture.Expected)
	if !errors.Is(err, authority.ErrUnavailable) || strings.Contains(err.Error(), "private-secret-marker") {
		t.Fatal("secret getter error escaped")
	}
}

func TestCancellationAndRPCBudgetJoinCooperativeRequest(t *testing.T) {
	for _, mode := range []string{"caller cancel", "RPC timeout"} {
		t.Run(mode, func(t *testing.T) {
			h, key := setup(t)
			entered := make(chan struct{})
			exited := make(chan struct{})
			h.mu.Lock()
			h.serve = func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(entered)
				<-r.Context().Done()
				close(exited)
			}
			h.mu.Unlock()
			budget := time.Second
			if mode == "RPC timeout" {
				budget = 250 * time.Millisecond
			}

			c := client(t, h, fixed(key), budget)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			done := make(chan error, 1)
			go func() {
				_, err := c.Check(ctx, h.fixture.Expected)
				done <- err
			}()

			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("authority request did not start")
			}

			if mode == "caller cancel" {
				cancel()
			}

			select {
			case err := <-done:
				if mode == "caller cancel" && !errors.Is(err, context.Canceled) {
					t.Fatal("caller cancellation lost")
				}
				if mode == "RPC timeout" && !errors.Is(err, authority.ErrUnavailable) {
					t.Fatal("RPC deadline did not close access")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("client request did not join")
			}

			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				t.Fatal("fixture handler did not observe cancellation")
			}
		})
	}
}

func TestAmbiguousOrUnboundedResponseHeadersAreRejected(t *testing.T) {
	h, key := setup(t)
	c := client(t, h, fixed(key), time.Second)

	for _, tc := range []struct {
		name   string
		change func(http.Header)
	}{
		{"wrong media", func(header http.Header) { header.Set("Content-Type", "text/html") }},
		{"duplicate media", func(header http.Header) { header.Add("Content-Type", "application/json") }},
		{"cache enabled", func(header http.Header) { header.Set("Cache-Control", "public") }},
		{"duplicate cache", func(header http.Header) { header.Add("Cache-Control", "public") }},
		{"encoded body", func(header http.Header) { header.Set("Content-Encoding", "gzip") }},
		{"header byte limit", func(header http.Header) { header.Set("X-Unbounded", strings.Repeat("x", 8192)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h.mu.Lock()
			h.headers = tc.change
			h.mu.Unlock()
			decision, err := c.Check(context.Background(), h.fixture.Expected)
			if !errors.Is(err, authority.ErrUnavailable) || decision.MemberID != "" {
				t.Fatal("unsafe response header accepted")
			}
		})
	}
}

func TestUnsafeEndpointAndTLSConfigurationAreRejected(t *testing.T) {
	provider := fixed(secret(t))

	for _, endpoint := range []string{
		"http://authority.invalid" + authority.Path,
		"https://name:secret@authority.invalid" + authority.Path,
		"https://authority.invalid" + authority.Path + "?token=secret",
		"https://authority.invalid/other",
	} {
		if _, err := authority.New(authority.Options{
			Endpoint:   endpoint,
			Credential: provider,
			Timeout:    time.Second,
		}); !errors.Is(err, authority.ErrConfig) {
			t.Fatal("unsafe endpoint accepted")
		}
	}

	h, key := setup(t)
	transport := h.server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.InsecureSkipVerify = true
	if _, err := authority.New(authority.Options{
		Endpoint:   h.server.URL + authority.Path,
		Credential: fixed(key),
		Timeout:    time.Second,
		Transport:  transport,
	}); !errors.Is(err, authority.ErrConfig) {
		t.Fatal("insecure TLS accepted")
	}
}
