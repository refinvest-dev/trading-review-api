// Package granttoken issues and checks opaque single-segment tokens whose SHA-256 is what a server stores.
// It holds no business rule: the redemption path and the secret come from the caller.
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
)

const (
	partBytes = 32
	// minSecretBytes keeps the MAC key at least as large as its digest.
	minSecretBytes = sha256.Size
	encodedPart    = 43
	tokenLength    = 2*encodedPart + 1
)

var ErrConfig = errors.New("invalid grant token settings")

var encoding = base64.RawURLEncoding.Strict()

type Tokens struct {
	secret []byte
	prefix string
}

// New copies the secret. baseURL is the https origin Compute uses to reach the redemption route and path the
// prefix of that route, ending in a slash.
func New(secret []byte, baseURL, path string) (*Tokens, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || len(secret) < minSecretBytes || parsed.Scheme != "https" || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") ||
		!strings.HasPrefix(path, "/") || !strings.HasSuffix(path, "/") {
		return nil, ErrConfig
	}
	return &Tokens{secret: append([]byte(nil), secret...), prefix: "https://" + parsed.Host + path}, nil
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
