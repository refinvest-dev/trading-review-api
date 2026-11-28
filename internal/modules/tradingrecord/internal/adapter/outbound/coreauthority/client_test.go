package coreauthority

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

const outboundCredential = "B000000000000000000000000000000000000000000"

func expected() authority.Expected {
	return authority.Expected{
		Profile: authority.MetadataProfile,
		Token:   "original.compact.token", Subject: "9007199254740993", Actor: "core-api",
		Issuer: "https://issuer.invalid/delegation", JTI: "test-jti", IssuedAt: 1794096000,
		NotBefore: 1794096000, ExpiresAt: 1794096060,
	}
}

func reply(e authority.Expected, nonce string) map[string]any {
	hash := sha256.Sum256([]byte(e.Token))
	return map[string]any{
		"active": true, "checkId": nonce, "tokenSha256": hex.EncodeToString(hash[:]),
		"checkedAt": "2026-11-08T00:00:00Z", "sub": e.Subject, "actor": e.Actor,
		"iss": e.Issuer, "aud": e.Profile.Audience(), "scope": e.Profile.Scope(), "jti": e.JTI,
		"exp": e.ExpiresAt, "policyRevision": "9223372036854775807",
	}
}

func optionsFor(server *httptest.Server) Options {
	ca := x509.NewCertPool()
	ca.AddCert(server.Certificate())
	return Options{
		Endpoint: server.URL + Path, RootCAs: ca, Timeout: time.Second, MaxConnections: 2,
		Credential: func(context.Context) (string, error) { return outboundCredential, nil },
	}
}

func TestReplyStrictBinding(t *testing.T) {
	e := expected()
	nonce := strings.Repeat("1", 32)
	for name, mutate := range map[string]func(map[string]any){
		"nonce":             func(m map[string]any) { m["checkId"] = "wrong" },
		"hash":              func(m map[string]any) { m["tokenSha256"] = "wrong" },
		"subject":           func(m map[string]any) { m["sub"] = "2" },
		"actor":             func(m map[string]any) { m["actor"] = "gateway" },
		"issuer":            func(m map[string]any) { m["iss"] = "other" },
		"audience":          func(m map[string]any) { m["aud"] = []string{authority.Audience} },
		"scope":             func(m map[string]any) { m["scope"] = "write" },
		"jti":               func(m map[string]any) { m["jti"] = "other" },
		"expiry":            func(m map[string]any) { m["exp"] = e.ExpiresAt + 1 },
		"fraction":          func(m map[string]any) { m["exp"] = 1.5 },
		"revision":          func(m map[string]any) { m["policyRevision"] = "01" },
		"zone":              func(m map[string]any) { m["checkedAt"] = "2026-11-08T09:00:00+09:00" },
		"missing":           func(m map[string]any) { delete(m, "sub") },
		"unknown":           func(m map[string]any) { m["role"] = "ADMIN" },
		"case":              func(m map[string]any) { m["Sub"] = m["sub"]; delete(m, "sub") },
		"false with claims": func(m map[string]any) { m["active"] = false },
	} {
		t.Run(name, func(t *testing.T) {
			fields := reply(e, nonce)
			mutate(fields)
			data, _ := json.Marshal(fields)
			if d, err := decision(data, e, nonce); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) || d.MemberID != "" {
				t.Fatal("malformed bound reply accepted")
			}
		})
	}

	fields := reply(e, nonce)
	data, _ := json.Marshal(fields)
	for _, raw := range []string{
		strings.TrimSuffix(string(data), "}") + `,"active":true}`,
		strings.Replace(string(data), `"test-jti"`, `"\uD800"`, 1),
		string(data) + `{}`,
	} {
		if _, err := decision([]byte(raw), e, nonce); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
			t.Fatal("ambiguous JSON accepted")
		}
	}
	if d, err := decision(data, e, nonce); err != nil || d.MemberID != e.Subject || d.PolicyRevision != "9223372036854775807" {
		t.Fatal("valid bound reply rejected")
	}
	fields = map[string]any{"active": false, "checkId": fields["checkId"], "tokenSha256": fields["tokenSha256"], "checkedAt": fields["checkedAt"]}
	data, _ = json.Marshal(fields)
	if _, err := decision(data, e, nonce); !errors.Is(err, owneradmission.ErrMemberDenied) {
		t.Fatal("inactive reply classification lost")
	}
}

func TestTLSRequestAndFreshNonceWithoutProxy(t *testing.T) {
	e := expected()
	seen := make(map[string]bool)
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body map[string]string
		data, _ := io.ReadAll(io.LimitReader(r.Body, 8193))
		if r.Method != "POST" || r.URL.Path != Path || r.Header.Get("Authorization") != "Bearer "+outboundCredential ||
			r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Accept-Encoding") != "" ||
			json.Unmarshal(data, &body) != nil || len(body) != 3 || body["delegation"] != e.Token || body["expectedActor"] != e.Actor {
			t.Error("request contract mismatch")
		}
		if len(body["checkId"]) != 32 || seen[body["checkId"]] {
			t.Error("nonce missing or reused")
		}
		seen[body["checkId"]] = true
		w.Header().Set("Content-Type", "application/json;charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply(e, body["checkId"]))
	}))
	defer server.Close()
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	o := optionsFor(server)
	client, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for i := 0; i < 2; i++ {
		if _, err := client.Check(context.Background(), e); err != nil {
			t.Fatal("TLS authority check failed", err)
		}
	}
	if requests.Load() != 2 {
		t.Fatal("authority was cached")
	}
	client.Close()
	if _, err := client.Check(context.Background(), e); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) || requests.Load() != 2 {
		t.Fatal("closed client sent a request")
	}
}

func TestTLSProtocolFailuresAreClosed(t *testing.T) {
	for _, kind := range []string{"status", "redirect", "media", "cache", "encoding", "duplicate header", "oversize", "read failure", "bad JSON"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body map[string]string
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("test request unavailable")
					return
				}
				data, _ := json.Marshal(reply(expected(), body["checkId"]))
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				switch kind {
				case "status":
					w.WriteHeader(403)
				case "redirect":
					w.Header().Set("Location", "/unexpected")
					w.WriteHeader(307)
				case "media":
					w.Header().Set("Content-Type", "text/plain")
				case "cache":
					w.Header().Del("Cache-Control")
				case "encoding":
					w.Header().Set("Content-Encoding", "gzip")
				case "duplicate header":
					w.Header().Add("Content-Type", "application/json")
				case "oversize":
					data = append(data, []byte(strings.Repeat(" ", 4097-len(data)))...)
				case "read failure":
					w.Header().Set("Content-Length", "1024")
				case "bad JSON":
					data = []byte(`{}`)
				}
				w.Write(data)
			}))
			defer server.Close()
			client, err := New(optionsFor(server))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if d, err := client.Check(context.Background(), expected()); !errors.Is(err, owneradmission.ErrAuthorityUnavailable) || d.MemberID != "" || calls.Load() != 1 {
				t.Fatal("unsafe response released authority")
			}
		})
	}
}

func TestTrustCredentialAndDeadlineFailures(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer server.Close()
	for _, kind := range []string{"wrong CA", "reused credential", "credential error", "RPC deadline", "parent deadline", "parent cancel"} {
		t.Run(kind, func(t *testing.T) {
			before := calls.Load()
			o := optionsFor(server)
			want := owneradmission.ErrAuthorityUnavailable
			ctx := context.Background()
			cancel := func() {}
			switch kind {
			case "wrong CA":
				o.RootCAs = x509.NewCertPool()
			case "reused credential":
				o.ForbiddenCredentials = []string{outboundCredential}
			case "credential error":
				o.Credential = func(context.Context) (string, error) { return "", errors.New("secret") }
			case "RPC deadline":
				o.Timeout = 50 * time.Millisecond
			case "parent deadline":
				ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
				want = context.DeadlineExceeded
			case "parent cancel":
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				want = context.Canceled
			}
			defer cancel()
			client, err := New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if kind == "wrong CA" {
				// A late mutation cannot expand the already-prepared CA trust snapshot.
				o.RootCAs.AddCert(server.Certificate())
			}
			if d, err := client.Check(ctx, expected()); !errors.Is(err, want) || d.MemberID != "" {
				t.Fatal("trust/timeout failure leaked a decision", err)
			}
			if !strings.Contains(kind, "deadline") && calls.Load() != before {
				t.Fatal("credential/trust/cancellation failure reached Core")
			}
		})
	}
}
