package delegation

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

type keyID struct{ issuer, kid string }

func (g *Gate) verify(compact, actor string, now int64, profile authority.Profile) (authority.Expected, error) {
	if !profile.Valid() || len(compact) == 0 || len(compact) > 4096 {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	parts := strings.Split(compact, ".")
	if len(parts) != 3 {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	decoded := make([][]byte, 3)
	for i, part := range parts {
		value, err := base64.RawURLEncoding.Strict().DecodeString(part)
		if err != nil || base64.RawURLEncoding.EncodeToString(value) != part {
			return authority.Expected{}, owneradmission.ErrDelegation
		}
		decoded[i] = value
	}
	header, err := strictjson.Object(decoded[0], "alg", "typ", "kid")
	if err != nil || len(header) != 3 {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	alg, algOK := text(header["alg"])
	typ, typOK := text(header["typ"])
	kid, kidOK := text(header["kid"])
	if !algOK || !typOK || !kidOK || alg != "RS256" || typ != "refinvest-user-delegation+jwt" || !boundedText(kid, 128) {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	claims, err := strictjson.Object(decoded[1], "iss", "aud", "sub", "act", "scope", "iat", "nbf", "exp", "jti")
	if err != nil || len(claims) != 9 {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	issuer, ok := text(claims["iss"])
	key := g.keys[keyID{issuer, kid}]
	if !ok || key == nil || len(decoded[2]) != key.Size() {
		return authority.Expected{}, owneradmission.ErrDelegation
	}

	// The library verifies the original signed compact bytes. This adapter owns the stricter ADR profile below.
	parser := jwt.NewParser(jwt.WithValidMethods([]string{"RS256"}), jwt.WithJSONNumber(), jwt.WithStrictDecoding(), jwt.WithoutClaimsValidation())
	parsed, err := parser.ParseWithClaims(compact, jwt.MapClaims{}, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodRS256 {
			return nil, owneradmission.ErrDelegation
		}
		return key, nil
	})
	if err != nil || parsed == nil || !parsed.Valid {
		return authority.Expected{}, owneradmission.ErrDelegation
	}

	audience, audienceOK := text(claims["aud"])
	subject, subjectOK := text(claims["sub"])
	scope, scopeOK := text(claims["scope"])
	jti, jtiOK := text(claims["jti"])
	act, err := strictjson.Object(claims["act"], "sub")
	if err != nil || len(act) != 1 {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	boundActor, actorOK := text(act["sub"])
	iat, iatOK := integer(claims["iat"])
	nbf, nbfOK := integer(claims["nbf"])
	exp, expOK := integer(claims["exp"])
	if !audienceOK || !subjectOK || !scopeOK || !jtiOK || !actorOK || !iatOK || !nbfOK || !expOK ||
		audience != profile.Audience() ||
		!positiveID(subject) || boundActor != actor || !boundedText(jti, 128) || !validTime(iat, nbf, exp, now) {
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	if scope != profile.Scope() {
		if profile == authority.BookDeleteProfile || profile == authority.AccountDeleteProfile ||
			profile == authority.ImportArtifactDeleteProfile || profile == authority.ImportSessionDeleteProfile {
			// A verified deletion token for another scope grants no access here.
			return authority.Expected{}, owneradmission.ErrForbidden
		}
		return authority.Expected{}, owneradmission.ErrDelegation
	}
	return authority.Expected{
		Profile: profile,
		Token:   compact, Subject: subject, Actor: actor, Issuer: issuer, JTI: jti,
		IssuedAt: iat, NotBefore: nbf, ExpiresAt: exp,
	}, nil
}

func text(raw json.RawMessage) (string, bool) {
	var value string
	if json.Unmarshal(raw, &value) != nil || !boundedText(value, 4096) {
		return "", false
	}
	return value, true
}

func integer(raw json.RawMessage) (int64, bool) {
	value, err := strconv.ParseInt(string(raw), 10, 64)
	return value, err == nil && value > 0
}

func boundedText(value string, maximum int) bool {
	if len(value) == 0 || len(value) > maximum || strings.TrimSpace(value) == "" || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func positiveID(value string) bool {
	number, err := strconv.ParseInt(value, 10, 64)
	return err == nil && number > 0 && strconv.FormatInt(number, 10) == value
}

func validTime(iat, nbf, exp, now int64) bool {
	return now >= 5 && now <= math.MaxInt64-5 && iat > 0 && nbf == iat && exp > iat && exp-iat <= 60 && iat <= now+5 && exp > now-5
}
