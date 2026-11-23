package memberauthority_test

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/authority"
	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/ingress"
)

const testIssuer = "https://issuer.invalid/delegation"

const testNow int64 = 1794096000

// These private keys exist only in test memory. Separate Kotlin public vectors have no private material.
var testKeys struct {
	sync.Once
	first, second *rsa.PrivateKey
	err           error
}

func signingKeys(t *testing.T) (*rsa.PrivateKey, *rsa.PrivateKey) {
	t.Helper()
	testKeys.Do(func() {
		testKeys.first, testKeys.err = rsa.GenerateKey(rand.Reader, 2048)
		if testKeys.err == nil {
			testKeys.second, testKeys.err = rsa.GenerateKey(rand.Reader, 2048)
		}
	})
	if testKeys.err != nil {
		t.Fatal(testKeys.err)
	}

	return testKeys.first, testKeys.second
}

func header(kid string) map[string]any {
	return map[string]any{
		"alg": "RS256",
		"typ": "refinvest-user-delegation+jwt",
		"kid": kid,
	}
}

func claims() map[string]any {
	return map[string]any{
		"iss":   testIssuer,
		"aud":   authority.Audience,
		"sub":   "9007199254740993",
		"act":   map[string]any{"sub": "core-api"},
		"scope": authority.Scope,
		"iat":   testNow,
		"nbf":   testNow,
		"exp":   testNow + 60,
		"jti":   "test-only-jti",
	}
}

func encodeJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}

	return b
}

func signRaw(t *testing.T, key *rsa.PrivateKey, h, c []byte) string {
	t.Helper()
	body := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	sum := sha256.Sum256([]byte(body))
	sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if e != nil {
		t.Fatal(e)
	}

	return body + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func sign(t *testing.T, key *rsa.PrivateKey, h, c map[string]any) string {
	t.Helper()
	return signRaw(t, key, encodeJSON(t, h), encodeJSON(t, c))
}

func options(
	key *rsa.PrivateKey,
	credential string,
	check func(context.Context, authority.Expected) (authority.Decision, error),
) ingress.Options {
	return ingress.Options{
		Keys: []ingress.Key{{
			Issuer: testIssuer,
			KID:    "k1",
			Public: &key.PublicKey,
		}},
		Callers: []ingress.Caller{{
			ID:          "core-api",
			Credentials: []string{credential},
			ReadAllowed: true,
		}},
		Now:            func() time.Time { return time.Unix(testNow, 0) },
		CheckAuthority: check,
	}
}

func newGate(t *testing.T, o ingress.Options) *ingress.Gate {
	t.Helper()
	g, e := ingress.New(o)
	if e != nil {
		t.Fatal(e)
	}

	return g
}

func TestSignedIngressReachesTLSAuthorityAndFreshDenial(t *testing.T) {
	key, _ := signingKeys(t)
	h, outbound := setup(t)
	inbound := secret(t)
	token := sign(t, key, header("k1"), claims())
	h.fixture.Expected = authority.Expected{
		Delegation: token,
		Subject:    "9007199254740993",
		Actor:      "core-api",
		Issuer:     testIssuer,
		Audience:   authority.Audience,
		Scope:      authority.Scope,
		JTI:        "test-only-jti",
		ExpiresAt:  testNow + 60,
	}

	for k, v := range map[string]any{
		"sub": "9007199254740993",
		"iss": testIssuer,
		"jti": "test-only-jti",
		"exp": testNow + 60,
	} {
		h.fixture.Active[k] = v
	}

	c := client(t, h, fixed(outbound), time.Second)
	g := newGate(t, options(key, inbound, c.Check))
	d, e := g.Check(context.Background(), inbound, token)
	if e != nil || d.MemberID != "9007199254740993" {
		t.Fatalf("signed TLS allow: %v", e)
	}

	h.mu.Lock()
	h.active = false
	h.mu.Unlock()
	if _, e = g.Check(context.Background(), inbound, token); !errors.Is(e, authority.ErrDenied) {
		t.Fatalf("fresh deny: %v", e)
	}

	if h.calls.Load() != 2 {
		t.Fatal("one fresh authority check per valid request required")
	}
	// The outbound Core-target key must not authenticate Core-to-Go ingress.
	if _, e = g.Check(context.Background(), outbound, token); !errors.Is(e, ingress.ErrService) {
		t.Fatalf("credential direction: %v", e)
	}

	if h.calls.Load() != 2 {
		t.Fatal("unauthenticated request reached authority")
	}
}

func TestIngressRejectsProfileAndSignatureBeforeAuthority(t *testing.T) {
	key, other := signingKeys(t)
	credential := secret(t)
	var calls atomic.Int32
	g := newGate(t, options(key, credential, func(context.Context, authority.Expected) (authority.Decision, error) {
		calls.Add(1)
		return authority.Decision{}, nil
	}))
	valid := sign(t, key, header("k1"), claims())
	cases := []struct {
		name   string
		mutate func(map[string]any, map[string]any)
	}{
		{"algorithm none", func(h, c map[string]any) { h["alg"] = "none" }},
		{"HS256", func(h, c map[string]any) { h["alg"] = "HS256" }},
		{"browser type", func(h, c map[string]any) { h["typ"] = "JWT" }},
		{"unknown kid", func(h, c map[string]any) { h["kid"] = "unknown" }},
		{"untrusted issuer", func(h, c map[string]any) { c["iss"] = "https://other.invalid" }},
		{"aud array", func(h, c map[string]any) { c["aud"] = []string{authority.Audience} }},
		{"wrong audience", func(h, c map[string]any) { c["aud"] = "browser" }},
		{"actor mismatch", func(h, c map[string]any) { c["act"] = map[string]any{"sub": "gateway"} }},
		{"nested actor extension", func(h, c map[string]any) {
			c["act"] = map[string]any{"sub": "core-api", "act": map[string]any{"sub": "gateway"}}
		}},
		{"admin scope", func(h, c map[string]any) { c["scope"] = "admin" }},
		{"numeric sub", func(h, c map[string]any) { c["sub"] = int64(9007199254740993) }},
		{"noncanonical sub", func(h, c map[string]any) { c["sub"] = "01" }},
		{"overflow sub", func(h, c map[string]any) { c["sub"] = "9223372036854775808" }},
		{
			"expired boundary",
			func(h, c map[string]any) {
				c["iat"] = testNow - 65
				c["nbf"] = testNow - 65
				c["exp"] = testNow - 5
			},
		},
		{
			"future iat",
			func(h, c map[string]any) {
				c["iat"] = testNow + 6
				c["nbf"] = testNow + 6
				c["exp"] = testNow + 66
			},
		},
		{"nbf mismatch", func(h, c map[string]any) { c["nbf"] = testNow - 1 }},
		{"TTL 61", func(h, c map[string]any) { c["exp"] = testNow + 61 }},
		{"zero TTL", func(h, c map[string]any) { c["exp"] = testNow }},
		{"overflow expiry", func(h, c map[string]any) { c["exp"] = json.Number("9223372036854775808") }},
		{"fractional time", func(h, c map[string]any) { c["iat"] = json.Number("1794096000.0") }},
		{"exponent time", func(h, c map[string]any) { c["exp"] = json.Number("179409606e1") }},
		{"null nbf", func(h, c map[string]any) { c["nbf"] = nil }},
		{"missing jti", func(h, c map[string]any) { delete(c, "jti") }},
		{"empty jti", func(h, c map[string]any) { c["jti"] = "" }},
		{"control jti", func(h, c map[string]any) { c["jti"] = "secret\nvalue" }},
		{"null act", func(h, c map[string]any) { c["act"] = nil }},
		{"unknown claim", func(h, c map[string]any) { c["role"] = "ADMIN" }},
	}

	for _, name := range []string{"jku", "jwk", "x5u", "crit", "b64"} {
		n := name
		cases = append(cases, struct {
			name   string
			mutate func(map[string]any, map[string]any)
		}{"header " + n, func(h, c map[string]any) { h[n] = "https://untrusted.invalid" }})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, c := header("k1"), claims()
			tc.mutate(h, c)
			_, e := g.Check(context.Background(), credential, sign(t, key, h, c))
			if !errors.Is(e, ingress.ErrDelegation) {
				t.Fatalf("unexpected result: %v", e)
			}
		})
	}

	parts := strings.Split(valid, ".")
	modified := claims()
	modified["sub"] = "2"
	mac := hmac.New(sha256.New, []byte(key.PublicKey.N.String()))
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))

	for name, token := range map[string]string{
		"other private key":         sign(t, other, header("k1"), claims()),
		"payload tamper":            parts[0] + "." + base64.RawURLEncoding.EncodeToString(encodeJSON(t, modified)) + "." + parts[2],
		"HMAC public key confusion": parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)),
		"signature truncation":      parts[0] + "." + parts[1] + "." + parts[2][:20],
		"empty signature":           parts[0] + "." + parts[1] + ".",
		"padded segment":            parts[0] + "=." + parts[1] + "." + parts[2],
		"newline segment":           parts[0] + "\n." + parts[1] + "." + parts[2],
		"oversize":                  strings.Repeat("x", 4097),
		"extra segment":             valid + ".x",
		"empty":                     "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := g.Check(context.Background(), credential, token); !errors.Is(e, ingress.ErrDelegation) {
				t.Fatalf("unexpected result: %v", e)
			}
		})
	}

	if calls.Load() != 0 {
		t.Fatal("invalid delegation reached authority")
	}
}

func TestIngressRejectsAmbiguousSignedJSON(t *testing.T) {
	key, _ := signingKeys(t)
	credential := secret(t)
	var calls atomic.Int32
	g := newGate(t, options(key, credential, func(context.Context, authority.Expected) (authority.Decision, error) {
		calls.Add(1)
		return authority.Decision{}, nil
	}))
	h, c := encodeJSON(t, header("k1")), encodeJSON(t, claims())

	for name, body := range map[string][]byte{
		"duplicate sub":          append([]byte(`{"sub":"2",`), c[1:]...),
		"escaped duplicate":      append([]byte(`{"\u0073ub":"2",`), c[1:]...),
		"case variant":           []byte(strings.Replace(string(c), `"sub":"9007199254740993"`, `"SUB":"9007199254740993"`, 1)),
		"duplicate nested actor": []byte(strings.Replace(string(c), `"act":{"sub":"core-api"}`, `"act":{"sub":"core-api","sub":"core-api"}`, 1)),
		"extra JSON":             append(append([]byte{}, c...), []byte(` {}`)...),
		"invalid UTF8":           []byte(strings.Replace(string(c), "test-only-jti", string([]byte{0xff}), 1)),
		"unpaired surrogate":     []byte(strings.Replace(string(c), "test-only-jti", `\ud800`, 1)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := g.Check(context.Background(), credential, signRaw(t, key, h, body)); !errors.Is(e, ingress.ErrDelegation) {
				t.Fatalf("unexpected result: %v", e)
			}
		})
	}

	t.Run("duplicate header", func(t *testing.T) {
		bad := append([]byte(`{"alg":"RS256",`), h[1:]...)
		if _, e := g.Check(context.Background(), credential, signRaw(t, key, bad, c)); !errors.Is(e, ingress.ErrDelegation) {
			t.Fatalf("unexpected result: %v", e)
		}
	})
	if calls.Load() != 0 {
		t.Fatal("ambiguous JSON reached authority")
	}
}

func TestIngressClockBoundariesAndRPCExpiry(t *testing.T) {
	key, _ := signingKeys(t)
	credential := secret(t)

	for _, tc := range []struct {
		name    string
		issued  int64
		expires int64
		now     int64
		valid   bool
	}{
		{"future leeway inclusive", testNow + 5, testNow + 65, testNow, true},
		{"expiry leeway inside", testNow - 64, testNow - 4, testNow, true},
		{"expiry leeway exclusive", testNow - 65, testNow - 5, testNow, false},
		{"max int64 not wrapped", math.MaxInt64 - 60, math.MaxInt64, testNow, false},
		{"bad clock not wrapped", testNow, testNow + 60, math.MaxInt64, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := claims()
			c["iat"], c["nbf"], c["exp"] = tc.issued, tc.issued, tc.expires
			o := options(key, credential, func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			})
			o.Now = func() time.Time { return time.Unix(tc.now, 0) }
			_, e := newGate(t, o).Check(context.Background(), credential, sign(t, key, header("k1"), c))
			if (e == nil) != tc.valid {
				t.Fatalf("valid=%t result=%v", tc.valid, e)
			}
		})
	}

	var now atomic.Int64
	now.Store(testNow)
	o := options(key, credential, func(_ context.Context, e authority.Expected) (authority.Decision, error) {
		now.Store(testNow + 65)
		return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
	})
	o.Now = func() time.Time { return time.Unix(now.Load(), 0) }
	if _, e := newGate(t, o).Check(context.Background(), credential, sign(t, key, header("k1"), claims())); !errors.Is(e, ingress.ErrDelegation) {
		t.Fatalf("expired during RPC: %v", e)
	}
}

func TestIngressTrustRotationAndInputOwnership(t *testing.T) {
	key, second := signingKeys(t)
	old, newCredential := secret(t), secret(t)
	check := func(_ context.Context, e authority.Expected) (authority.Decision, error) {
		return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
	}
	o := options(key, old, check)
	o.Keys = append(o.Keys, ingress.Key{
		Issuer: testIssuer,
		KID:    "k2",
		Public: &second.PublicKey,
	})
	o.Callers[0].Credentials = append(o.Callers[0].Credentials, newCredential)
	overlap := newGate(t, o)

	for _, pair := range []struct {
		secret, kid string
		key         *rsa.PrivateKey
	}{{old, "k1", key}, {newCredential, "k2", second}} {
		if _, e := overlap.Check(context.Background(), pair.secret, sign(t, pair.key, header(pair.kid), claims())); e != nil {
			t.Fatal(e)
		}
	}

	o.Keys = o.Keys[1:]
	o.Callers[0].Credentials = []string{newCredential}
	retired := newGate(t, o)
	if _, e := retired.Check(context.Background(), old, sign(t, key, header("k1"), claims())); !errors.Is(e, ingress.ErrService) {
		t.Fatal("retired service key accepted")
	}

	if _, e := retired.Check(context.Background(), newCredential, sign(t, key, header("k1"), claims())); !errors.Is(e, ingress.ErrDelegation) {
		t.Fatal("retired signing key accepted")
	}

	if _, e := retired.Check(context.Background(), newCredential, sign(t, second, header("k2"), claims())); e != nil {
		t.Fatal(e)
	}
	// Mutation of caller-owned slices and big.Int after New cannot change the trust snapshot.
	copyPublic := rsa.PublicKey{N: new(big.Int).Set(key.N), E: key.E}
	original := options(key, old, check)
	original.Keys[0].Public = &copyPublic
	g := newGate(t, original)
	copyPublic.N.SetInt64(3)
	original.Keys[0].Issuer = "other"
	original.Callers[0].Credentials[0] = newCredential
	original.Callers[0].ReadAllowed = false
	if _, e := g.Check(context.Background(), old, sign(t, key, header("k1"), claims())); e != nil {
		t.Fatalf("trust snapshot changed: %v", e)
	}
}

func TestIngressFailClosedAndContext(t *testing.T) {
	key, _ := signingKeys(t)
	credential := secret(t)
	token := sign(t, key, header("k1"), claims())

	for _, tc := range []struct {
		name      string
		decision  authority.Decision
		err, want error
	}{
		{"inactive", authority.Decision{}, authority.ErrDenied, authority.ErrDenied},
		{
			"outage",
			authority.Decision{},
			fmt.Errorf("private token and URL must not escape"),
			authority.ErrUnavailable,
		},
		{"wrong member", authority.Decision{MemberID: "2", PolicyRevision: "1"}, nil, authority.ErrUnavailable},
		{
			"invalid revision",
			authority.Decision{MemberID: "9007199254740993", PolicyRevision: "01"},
			nil,
			authority.ErrUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := options(
				key,
				credential,
				func(context.Context, authority.Expected) (authority.Decision, error) { return tc.decision, tc.err },
			)
			d, e := newGate(t, o).Check(context.Background(), credential, token)
			if !errors.Is(e, tc.want) || d.MemberID != "" || strings.Contains(e.Error(), "private") {
				t.Fatalf("unexpected result: %v", e)
			}
		})
	}

	var calls atomic.Int32
	o := options(key, credential, func(context.Context, authority.Expected) (authority.Decision, error) {
		calls.Add(1)
		return authority.Decision{}, nil
	})
	o.Callers[0].ReadAllowed = false
	if _, e := newGate(t, o).Check(context.Background(), credential, token); !errors.Is(e, ingress.ErrForbidden) ||
		calls.Load() != 0 {
		t.Fatal("forbidden caller reached authority")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o.Callers[0].ReadAllowed = true
	if _, e := newGate(t, o).Check(ctx, credential, token); !errors.Is(e, context.Canceled) ||
		calls.Load() != 0 {
		t.Fatal("pre-canceled call reached authority")
	}

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()

	o.CheckAuthority = func(context.Context, authority.Expected) (authority.Decision, error) {
		cancel()
		return authority.Decision{MemberID: "9007199254740993", PolicyRevision: "1"}, nil
	}
	if _, e := newGate(t, o).Check(ctx, credential, token); !errors.Is(e, context.Canceled) {
		t.Fatal("cancel during authority lost")
	}

	var zero ingress.Gate
	if _, e := zero.Check(context.Background(), credential, token); !errors.Is(e, ingress.ErrConfig) {
		t.Fatal("zero gate accepted")
	}
}

func TestIngressRejectsInvalidConfiguration(t *testing.T) {
	key, _ := signingKeys(t)
	credential := secret(t)
	check := func(context.Context, authority.Expected) (authority.Decision, error) {
		return authority.Decision{}, nil
	}

	for name, mutate := range map[string]func(*ingress.Options){
		"nil clock":        func(o *ingress.Options) { o.Now = nil },
		"nil authority":    func(o *ingress.Options) { o.CheckAuthority = nil },
		"nil public key":   func(o *ingress.Options) { o.Keys[0].Public = nil },
		"weak key":         func(o *ingress.Options) { o.Keys[0].Public = &rsa.PublicKey{N: big.NewInt(3), E: 65537} },
		"duplicate key":    func(o *ingress.Options) { o.Keys = append(o.Keys, o.Keys[0]) },
		"no keys":          func(o *ingress.Options) { o.Keys = nil },
		"duplicate caller": func(o *ingress.Options) { o.Callers = append(o.Callers, o.Callers[0]) },
		"same secret different actor": func(o *ingress.Options) {
			o.Callers = append(o.Callers, ingress.Caller{ID: "gateway", Credentials: []string{credential}})
		},
		"short secret":  func(o *ingress.Options) { o.Callers[0].Credentials = []string{"short"} },
		"empty callers": func(o *ingress.Options) { o.Callers = nil },
	} {
		t.Run(name, func(t *testing.T) {
			o := options(key, credential, check)
			mutate(&o)
			if g, e := ingress.New(o); g != nil || !errors.Is(e, ingress.ErrConfig) {
				t.Fatal("invalid config accepted")
			}
		})
	}
}
