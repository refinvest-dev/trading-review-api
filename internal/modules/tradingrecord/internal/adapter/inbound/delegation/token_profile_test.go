package delegation_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func header() map[string]any {
	return map[string]any{"alg": "RS256", "typ": "refinvest-user-delegation+jwt", "kid": "k1"}
}

// signedToken signs the exact bytes, so a case can hold what a JWT library would not write.
func signedToken(t *testing.T, header, claims any, padding int) string {
	t.Helper()
	var parts []string
	for _, value := range []any{header, claims} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, base64.RawURLEncoding.EncodeToString(raw))
	}
	if padding > 0 {
		raw, err := json.Marshal(claims)
		if err != nil {
			t.Fatal(err)
		}
		parts[1] = base64.RawURLEncoding.EncodeToString([]byte(string(raw) + strings.Repeat(" ", padding)))
	}

	digest := sha256.Sum256([]byte(strings.Join(parts, ".")))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key(t), crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(append(parts, base64.RawURLEncoding.EncodeToString(signature)), ".")
}

// readWith sends the token to the Account read and reports whether it reached the authority.
func readWith(t *testing.T, compact string) (error, bool) {
	t.Helper()
	checked := false
	o := options(t, new(int))
	o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
		checked = true
		return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
	}
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	_, err = gate.Account(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: compact, ResourceID: "1"})
	return err, checked
}

func requireInvalidToken(t *testing.T, compact string) {
	t.Helper()
	if err, checked := readWith(t, compact); !errors.Is(err, owneradmission.ErrDelegation) || checked {
		t.Fatalf("the token was not refused before the authority: checked %t, %v", checked, err)
	}
}

func requireValidToken(t *testing.T, compact string) {
	t.Helper()
	if err, checked := readWith(t, compact); err != nil || !checked {
		t.Fatalf("the token was refused: checked %t, %v", checked, err)
	}
}

func TestTokenHeaderIsExact(t *testing.T) {
	requireValidToken(t, signedToken(t, header(), claims(), 0))

	for name, change := range map[string]func(map[string]any){
		"other algorithm": func(h map[string]any) { h["alg"] = "RS384" },
		"no algorithm":    func(h map[string]any) { h["alg"] = "none" },
		"plain JWT type":  func(h map[string]any) { h["typ"] = "JWT" },
		"missing type":    func(h map[string]any) { delete(h, "typ") },
		"unknown key":     func(h map[string]any) { h["kid"] = "k2" },
		"extra field":     func(h map[string]any) { h["jku"] = "https://keys.invalid" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := header()
			change(changed)
			requireInvalidToken(t, signedToken(t, changed, claims(), 0))
		})
	}
}

func TestTokenIdentityIsExact(t *testing.T) {
	requireValidToken(t, token(t, func(c jwt.MapClaims) { c["jti"] = strings.Repeat("j", 128) }))

	for name, change := range map[string]func(jwt.MapClaims){
		"zero subject":     func(c jwt.MapClaims) { c["sub"] = "0" },
		"negative subject": func(c jwt.MapClaims) { c["sub"] = "-1" },
		"padded subject":   func(c jwt.MapClaims) { c["sub"] = "01" },
		"text subject":     func(c jwt.MapClaims) { c["sub"] = "member" },
		"long token ID":    func(c jwt.MapClaims) { c["jti"] = strings.Repeat("j", 129) },
		"empty token ID":   func(c jwt.MapClaims) { c["jti"] = "" },
		"missing token ID": func(c jwt.MapClaims) { delete(c, "jti") },
		"unknown issuer":   func(c jwt.MapClaims) { c["iss"] = "https://other.invalid" },
	} {
		t.Run(name, func(t *testing.T) { requireInvalidToken(t, token(t, change)) })
	}
}

// The policy allows a life of 60 seconds and a clock difference of 5 seconds.
func TestTokenTimeWindow(t *testing.T) {
	for _, tc := range []struct {
		name          string
		iat, nbf, exp int64
		valid         bool
	}{
		{"issued now", now, now, now + 60, true},
		{"issued 5 seconds ahead", now + 5, now + 5, now + 65, true},
		{"issued 6 seconds ahead", now + 6, now + 6, now + 66, false},
		{"expired 4 seconds ago", now - 64, now - 64, now - 4, true},
		{"expired 5 seconds ago", now - 65, now - 65, now - 5, false},
		{"life of 61 seconds", now, now, now + 61, false},
		{"valid before it was issued", now, now - 1, now + 60, false},
		{"valid after it was issued", now, now + 1, now + 60, false},
		{"expires when issued", now, now, now, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compact := token(t, func(c jwt.MapClaims) { c["iat"], c["nbf"], c["exp"] = tc.iat, tc.nbf, tc.exp })
			if tc.valid {
				requireValidToken(t, compact)
			} else {
				requireInvalidToken(t, compact)
			}
		})
	}
}

func TestTokenEncodingIsCanonicalAndBounded(t *testing.T) {
	valid := signedToken(t, header(), claims(), 0)
	room := 4096 - len(valid)
	fits := signedToken(t, header(), claims(), room*3/4-3)
	if len(fits) <= 4000 || len(fits) > 4096 {
		t.Fatal("the padded token does not test the limit", len(fits))
	}
	requireValidToken(t, fits)
	requireInvalidToken(t, signedToken(t, header(), claims(), room*3/4+9))

	parts := strings.Split(valid, ".")
	for name, compact := range map[string]string{
		"empty":                    "",
		"two parts":                strings.Join(parts[:2], "."),
		"four parts":               valid + ".e30",
		"line break in signature":  valid[:len(valid)-4] + "\n" + valid[len(valid)-4:],
		"padding":                  valid + "=",
		"signature of other bytes": parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte("{}")) + "." + parts[2],
		"no signature":             parts[0] + "." + parts[1] + ".",
	} {
		t.Run(name, func(t *testing.T) { requireInvalidToken(t, compact) })
	}
}
