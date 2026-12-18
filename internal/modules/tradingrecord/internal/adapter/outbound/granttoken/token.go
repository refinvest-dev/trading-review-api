// Package granttoken issues and checks the opaque tokens of artifact read grants.
package granttoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"strings"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
)

const (
	partBytes = 32
	// minSecretBytes keeps the MAC key at least as large as its digest.
	minSecretBytes = sha256.Size
	encodedPart    = 43
	tokenLength    = 2*encodedPart + 1
)

var ErrConfig = errors.New("invalid artifact grant token settings")

var encoding = base64.RawURLEncoding.Strict()

type Tokens struct {
	secret []byte
	prefix string
}

// New copies the secret. baseURL is the https origin Compute uses to reach the redemption route.
func New(secret []byte, baseURL string) (*Tokens, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || len(secret) < minSecretBytes || parsed.Scheme != "https" || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, ErrConfig
	}
	return &Tokens{secret: append([]byte(nil), secret...), prefix: "https://" + parsed.Host + artifactgrant.RedemptionPath}, nil
}

// Issue returns the hash to store and the secret URI to hand to Compute.
func (t *Tokens) Issue() (hash, accessURI string, err error) {
	var random [partBytes]byte
	if _, err := io.ReadFull(rand.Reader, random[:]); err != nil {
		return "", "", err
	}
	part := encoding.EncodeToString(random[:])
	token := part + "." + encoding.EncodeToString(t.mac(part))
	return digest(token), t.prefix + token, nil
}

// VerifiedHash returns the stored form of a token this issuer signed.
func (t *Tokens) VerifiedHash(token string) (string, bool) {
	if len(token) != tokenLength {
		return "", false
	}
	part, signature, ok := strings.Cut(token, ".")
	if !ok || len(part) != encodedPart {
		return "", false
	}
	mac, err := encoding.DecodeString(signature)
	if err != nil || !hmac.Equal(mac, t.mac(part)) {
		return "", false
	}
	return digest(token), true
}

func (t *Tokens) mac(part string) []byte {
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(part))
	return mac.Sum(nil)
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
