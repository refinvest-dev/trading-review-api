package delegation_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha256"
	_ "crypto/sha512"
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

	return signedText(t, key(t), crypto.SHA256, strings.Join(parts, "."))
}

func signedText(t *testing.T, signer *rsa.PrivateKey, hash crypto.Hash, text string) string {
	t.Helper()
	digest := hash.New()
	digest.Write([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, signer, hash, digest.Sum(nil))
	if err != nil {
		t.Fatal(err)
	}
	return text + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// withField adds the field to the end of the JSON object, even when the object already has it.
func withField(t *testing.T, object any, field string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	return json.RawMessage(strings.TrimSuffix(string(raw), "}") + "," + field + "}")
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

// Every other part of these tokens is valid, so only the signature can refuse them.
func TestTokenSignatureMustMatchItsContent(t *testing.T) {
	valid := signedToken(t, header(), claims(), 0)
	requireValidToken(t, valid)
	parts := strings.Split(valid, ".")

	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	otherMember := claims()
	otherMember["sub"] = "9007199254740994"
	otherParts := strings.Split(signedToken(t, header(), otherMember, 0), ".")
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	signature[len(signature)/2] ^= 1

	for name, compact := range map[string]string{
		"signed with another key":     signedText(t, stranger, crypto.SHA256, parts[0]+"."+parts[1]),
		"signature of another member": parts[0] + "." + otherParts[1] + "." + parts[2],
		"changed signature":           parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(signature),
	} {
		t.Run(name, func(t *testing.T) { requireInvalidToken(t, compact) })
	}
}

// The trusted key made these signatures, so only the algorithm can refuse them.
func TestTokenAlgorithmIsRS256Only(t *testing.T) {
	for name, hash := range map[string]crypto.Hash{"RS384": crypto.SHA384, "RS512": crypto.SHA512} {
		t.Run(name, func(t *testing.T) {
			changed := header()
			changed["alg"] = name
			parts := strings.Split(signedToken(t, changed, claims(), 0), ".")
			requireInvalidToken(t, signedText(t, key(t), hash, parts[0]+"."+parts[1]))
		})
	}
}

func TestTokenFieldsAreNotRepeated(t *testing.T) {
	twoActors := claims()
	twoActors["act"] = json.RawMessage(`{"sub":"gateway","sub":"core-api"}`)

	for name, compact := range map[string]string{
		"algorithm":       signedToken(t, withField(t, header(), `"alg":"RS256"`), claims(), 0),
		"key ID":          signedToken(t, withField(t, header(), `"kid":"k1"`), claims(), 0),
		"subject":         signedToken(t, header(), withField(t, claims(), `"sub":"9007199254740994"`), 0),
		"escaped subject": signedToken(t, header(), withField(t, claims(), `"s\u0075b":"9007199254740994"`), 0),
		"actor subject":   signedToken(t, header(), twoActors, 0),
	} {
		t.Run(name, func(t *testing.T) { requireInvalidToken(t, compact) })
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
		"blank token ID":   func(c jwt.MapClaims) { c["jti"] = " " },
		"control token ID": func(c jwt.MapClaims) { c["jti"] = "test\x00jti" },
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

func TestTokenLengthLimitIsExact(t *testing.T) {
	raw, err := json.Marshal(claims())
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.RawURLEncoding.EncodedLen
	unpadded := len(signedToken(t, header(), claims(), 0)) - encoded(len(raw))

	ofLength := func(want int) string {
		padding := 0
		for unpadded+encoded(len(raw)+padding) < want {
			padding++
		}
		compact := signedToken(t, header(), claims(), padding)
		if len(compact) != want {
			t.Fatal("the padded token does not test the limit", len(compact), want)
		}
		return compact
	}
	requireValidToken(t, ofLength(4096))
	requireInvalidToken(t, ofLength(4097))
}
