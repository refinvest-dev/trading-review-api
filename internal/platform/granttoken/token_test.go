package granttoken

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const testPath = "/internal/trading-review/artifact-grants/"

func TestTokensIssueVerifiableSingleSegmentURIs(t *testing.T) {
	tokens, err := New(bytes.Repeat([]byte{7}, 32), "https://trading.internal:8443", testPath)
	if err != nil {
		t.Fatal(err)
	}
	hash, uri, err := tokens.Issue()
	if err != nil {
		t.Fatal(err)
	}
	token, ok := strings.CutPrefix(uri, "https://trading.internal:8443/internal/trading-review/artifact-grants/")
	if !ok || strings.Contains(token, "/") {
		t.Fatal("unexpected access URI shape")
	}
	if got, ok := tokens.VerifiedHash(token); !ok || got != hash || len(hash) != 64 {
		t.Fatal("issued token was not verified to its stored hash")
	}

	second, _, err := tokens.Issue()
	if err != nil || second == hash {
		t.Fatal("tokens repeat")
	}

	other, _ := New(bytes.Repeat([]byte{8}, 32), "https://trading.internal:8443", testPath)
	last := "A"
	if strings.HasSuffix(token, last) {
		last = "E"
	}
	for name, candidate := range map[string]string{
		"tampered signature": token[:len(token)-1] + last,
		"tampered part":      "B" + token[1:],
		"no signature":       token[:43],
		"extra segment":      token + "x",
		"empty":              "",
	} {
		if candidate == token {
			continue
		}
		if _, ok := tokens.VerifiedHash(candidate); ok {
			t.Errorf("%s accepted", name)
		}
	}
	if _, ok := other.VerifiedHash(token); ok {
		t.Error("token signed by another secret accepted")
	}
}

func TestNewRefusesWeakSecretsAndUnsafeBaseURLs(t *testing.T) {
	secret := bytes.Repeat([]byte{7}, 32)
	if _, err := New(secret[:31], "https://trading.internal", testPath); !errors.Is(err, ErrConfig) {
		t.Error("short secret accepted")
	}
	for _, base := range []string{"", "http://trading.internal", "https://", "https://user@trading.internal",
		"https://trading.internal/prefix", "https://trading.internal?a=1", "https://trading.internal#x", "trading.internal"} {
		if _, err := New(secret, base, testPath); !errors.Is(err, ErrConfig) {
			t.Errorf("base URL %q accepted", base)
		}
	}
	for _, path := range []string{"", "grants/", "/grants"} {
		if _, err := New(secret, "https://trading.internal", path); !errors.Is(err, ErrConfig) {
			t.Errorf("path %q accepted", path)
		}
	}
}
