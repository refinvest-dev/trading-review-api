// Package ingress is a draft-profile experiment, never a production authenticator.
package ingress

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/authority"
)

var (
	ErrConfig     = errors.New("invalid ingress experiment configuration")
	ErrService    = errors.New("service authentication failed")
	ErrDelegation = errors.New("user delegation invalid")
	ErrForbidden  = errors.New("caller not allowed")
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	secretPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
)

type Key struct {
	Issuer, KID string
	Public      *rsa.PublicKey
}

type Caller struct {
	ID          string
	Credentials []string
	ReadAllowed bool
}

type Options struct {
	Keys    []Key
	Callers []Caller
	// Trusted composition callbacks: prompt, cooperative, no credential/token logging.
	Now            func() time.Time
	CheckAuthority func(context.Context, authority.Expected) (authority.Decision, error)
}

type keyID struct{ issuer, kid string }

type credential struct {
	hash    [32]byte
	caller  string
	allowed bool
}

type Gate struct {
	keys        map[keyID]*rsa.PublicKey
	credentials []credential
	now         func() time.Time
	check       func(context.Context, authority.Expected) (authority.Decision, error)
}

// New copies trust data. To rotate it, composition constructs a new immutable snapshot.
// This experiment deliberately supports only 2048..4096-bit RSA with exponent 65537.
func New(o Options) (*Gate, error) {
	if o.Now == nil ||
		o.CheckAuthority == nil ||
		len(o.Keys) == 0 ||
		len(o.Keys) > 32 ||
		len(o.Callers) == 0 ||
		len(o.Callers) > 64 {
		return nil, ErrConfig
	}

	g := &Gate{
		keys:  make(map[keyID]*rsa.PublicKey),
		now:   o.Now,
		check: o.CheckAuthority,
	}

	for _, key := range o.Keys {
		id := keyID{key.Issuer, key.KID}
		if !safeString(key.Issuer) ||
			!safeString(key.KID) ||
			key.Public == nil ||
			key.Public.N == nil ||
			key.Public.N.Sign() <= 0 ||
			key.Public.N.Bit(0) == 0 ||
			key.Public.N.BitLen() < 2048 ||
			key.Public.N.BitLen() > 4096 ||
			key.Public.E != 65537 ||
			g.keys[id] != nil {
			return nil, ErrConfig
		}

		g.keys[id] = &rsa.PublicKey{N: new(big.Int).Set(key.Public.N), E: key.Public.E}
	}

	callers := map[string]bool{}
	secrets := map[[32]byte]bool{}

	for _, c := range o.Callers {
		if !namePattern.MatchString(c.ID) || callers[c.ID] || len(c.Credentials) == 0 || len(c.Credentials) > 2 {
			return nil, ErrConfig
		}

		callers[c.ID] = true

		for _, value := range c.Credentials {
			hash := sha256.Sum256([]byte(value))
			if !secretPattern.MatchString(value) || secrets[hash] {
				return nil, ErrConfig
			}

			secrets[hash] = true
			g.credentials = append(g.credentials, credential{
				hash:    hash,
				caller:  c.ID,
				allowed: c.ReadAllowed,
			})
		}
	}

	return g, nil
}

func safeString(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}

	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return false
		}
	}

	return true
}

// object requires exact, case-sensitive names and rejects duplicate escaped names too.
func object(data []byte, names ...string) (map[string]json.RawMessage, error) {
	if !utf8.Valid(data) {
		return nil, ErrDelegation
	}

	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, ErrDelegation
	}

	allowed := map[string]bool{}

	for _, n := range names {
		allowed[n] = true
	}

	values := map[string]json.RawMessage{}

	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok || !allowed[name] || values[name] != nil {
			return nil, ErrDelegation
		}

		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, ErrDelegation
		}

		values[name] = value
	}

	if _, err = d.Token(); err != nil || len(values) != len(names) {
		return nil, ErrDelegation
	}

	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, ErrDelegation
	}

	return values, nil
}

func text(m map[string]json.RawMessage, k string) (string, bool) {
	var s string
	err := json.Unmarshal(m[k], &s)
	return s, err == nil && safeString(s)
}

func integer(m map[string]json.RawMessage, k string) (int64, bool) {
	var n int64
	err := json.Unmarshal(m[k], &n)
	return n, err == nil && n > 0
}

func positiveID(s string) bool {
	n, err := strconv.ParseInt(s, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == s
}

func decode(s string) ([]byte, error) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	if err != nil || base64.RawURLEncoding.EncodeToString(b) != s {
		return nil, ErrDelegation
	}

	return b, nil
}

func validTime(iat, nbf, exp, now int64) bool {
	return now >= 5 && now <= math.MaxInt64-5 && iat > 0 && nbf == iat && exp > iat && exp-iat <= 60 && iat <= now+5 && now-5 < exp
}

type verified struct {
	expected authority.Expected
	iat, nbf int64
}

func (g *Gate) verify(token, caller string) (verified, error) {
	if len(token) == 0 || len(token) > 4096 {
		return verified{}, ErrDelegation
	}

	p := strings.Split(token, ".")
	if len(p) != 3 {
		return verified{}, ErrDelegation
	}

	header, err := decode(p[0])
	if err != nil {
		return verified{}, ErrDelegation
	}

	claims, err := decode(p[1])
	if err != nil {
		return verified{}, ErrDelegation
	}

	signature, err := decode(p[2])
	if err != nil {
		return verified{}, ErrDelegation
	}

	h, err := object(header, "alg", "typ", "kid")
	if err != nil {
		return verified{}, ErrDelegation
	}

	alg, a := text(h, "alg")
	typ, b := text(h, "typ")
	kid, c := text(h, "kid")
	if !a || !b || !c || alg != "RS256" || typ != "refinvest-user-delegation+jwt" {
		return verified{}, ErrDelegation
	}

	m, err := object(claims, "iss", "aud", "sub", "act", "scope", "iat", "nbf", "exp", "jti")
	if err != nil {
		return verified{}, ErrDelegation
	}

	issuer, ok := text(m, "iss")
	if !ok {
		return verified{}, ErrDelegation
	}
	// Unverified issuer/kid only select a locally trusted key. Never fetch token URLs.
	key := g.keys[keyID{issuer, kid}]
	if key == nil || len(signature) != key.Size() {
		return verified{}, ErrDelegation
	}

	digest := sha256.Sum256([]byte(p[0] + "." + p[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return verified{}, ErrDelegation
	}

	aud, a := text(m, "aud")
	sub, b := text(m, "sub")
	scope, c := text(m, "scope")
	jti, d := text(m, "jti")
	actor, err := object(m["act"], "sub")
	if err != nil {
		return verified{}, ErrDelegation
	}

	act, e := text(actor, "sub")
	iat, f := integer(m, "iat")
	nbf, hOK := integer(m, "nbf")
	exp, i := integer(m, "exp")
	if !a ||
		!b ||
		!c ||
		!d ||
		!e ||
		!f ||
		!hOK ||
		!i ||
		aud != authority.Audience ||
		scope != authority.Scope ||
		!positiveID(sub) ||
		act != caller ||
		!validTime(iat, nbf, exp, g.now().Unix()) {
		return verified{}, ErrDelegation
	}

	return verified{
		expected: authority.Expected{
			Delegation: token,
			Subject:    sub,
			Actor:      act,
			Issuer:     issuer,
			Audience:   aud,
			Scope:      scope,
			JTI:        jti,
			ExpiresAt:  exp,
		},
		iat: iat,
		nbf: nbf,
	}, nil
}

// Check is the only admission path: service credential -> signature/profile -> authority.
// It returns a Member identity, never permission to skip TradingRecord resource guards.
func (g *Gate) Check(ctx context.Context, serviceCredential, token string) (authority.Decision, error) {
	if err := ctx.Err(); err != nil {
		return authority.Decision{}, err
	}

	if g == nil || g.check == nil {
		return authority.Decision{}, ErrConfig
	}

	if !secretPattern.MatchString(serviceCredential) {
		return authority.Decision{}, ErrService
	}

	hash := sha256.Sum256([]byte(serviceCredential))
	var caller string
	var allowed bool

	for _, candidate := range g.credentials {
		if subtle.ConstantTimeCompare(hash[:], candidate.hash[:]) == 1 {
			caller, allowed = candidate.caller, candidate.allowed
		}
	}

	if caller == "" {
		return authority.Decision{}, ErrService
	}

	v, err := g.verify(token, caller)
	if err != nil {
		return authority.Decision{}, err
	}

	if !allowed {
		return authority.Decision{}, ErrForbidden
	}

	if err := ctx.Err(); err != nil {
		return authority.Decision{}, err
	}

	decision, err := g.check(ctx, v.expected)
	if e := ctx.Err(); e != nil {
		return authority.Decision{}, e
	}

	if err != nil {
		if errors.Is(err, authority.ErrDenied) {
			return authority.Decision{}, authority.ErrDenied
		}

		return authority.Decision{}, authority.ErrUnavailable
	}
	// Conservative local experiment rule: do not return a principal that expired in the RPC.
	if !validTime(v.iat, v.nbf, v.expected.ExpiresAt, g.now().Unix()) {
		return authority.Decision{}, ErrDelegation
	}
	if decision.MemberID != v.expected.Subject || !positiveID(decision.PolicyRevision) {
		return authority.Decision{}, authority.ErrUnavailable
	}

	return decision, nil
}
