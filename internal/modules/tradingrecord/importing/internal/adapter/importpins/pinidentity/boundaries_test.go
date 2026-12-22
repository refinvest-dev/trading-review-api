package pinidentity_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	identity "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/adapter/importpins/pinidentity"
)

func asciiPin(t testing.TB) map[string]any {
	t.Helper()
	var node map[string]any
	if err := json.Unmarshal(readOracle(t).ValidCases[0].InputVersionSet, &node); err != nil {
		t.Fatal(err)
	}
	return node
}

// Boundary fixtures use ASCII keys (or a single non-ASCII map key) and values
// without HTML/control/line separators. Standard encoding/json is an independent
// canonical encoder for this restricted test builder, not for the full JCS rule.
func boundaryPin(t testing.TB, node map[string]any) string {
	t.Helper()
	encode := func(node any) []byte {
		raw, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, name := range []string{"normalizer", "reconstruction"} {
		component := node[name].(map[string]any)
		projection := map[string]any{}
		for key, field := range component {
			if key != "versionSetHash" {
				projection[key] = field
			}
		}
		hash := sha256.Sum256(encode(projection))
		component["versionSetHash"] = hex.EncodeToString(hash[:])
	}
	hash := sha256.Sum256(encode(map[string]any{"normalizer": node["normalizer"], "reconstruction": node["reconstruction"]}))
	node["versionSetHash"] = hex.EncodeToString(hash[:])
	return string(encode(node))
}

func assertFailure(t *testing.T, raw string, expected error) {
	t.Helper()
	result, err := identity.Verify(raw)
	if !errors.Is(err, expected) || result != (identity.Verification{}) {
		t.Fatalf("want zero result and %v, got %v", expected, err)
	}
}

func TestVerify_ByteAndDepthBounds_RejectBeforeUnboundedDecode(t *testing.T) {
	raw := string(readOracle(t).ValidCases[0].InputVersionSet)
	expected, err := identity.Verify(raw)
	if err != nil {
		t.Fatal(err)
	}

	atLimit := raw + strings.Repeat(" ", identity.MaxInputBytes-len(raw))
	actual, err := identity.Verify(atLimit)
	if err != nil || actual != expected {
		t.Fatalf("exact byte limit rejected or altered: %v", err)
	}
	assertFailure(t, atLimit+" ", identity.ErrLimit)
	assertFailure(t, strings.Repeat(`{"nested":`, 20)+`"leaf"`+strings.Repeat("}", 20), identity.ErrLimit)
	assertFailure(t, `{"normalizer":{"sourceDialectVersionsByArtifactRole":{"TRADE_HISTORY":{"x":"y"}}}}`, identity.ErrLimit)

	node := asciiPin(t)
	node["normalizer"].(map[string]any)["adapterVersion"] = `{[[{{}}]]}`
	if _, err := identity.Verify(boundaryPin(t, node)); err != nil {
		t.Fatalf("container characters inside a string affected depth: %v", err)
	}
	// Scalar length and UTF-8 byte length are independent budgets.
	assertFailure(t, `{"x":"`+strings.Repeat("가", 12000)+`"}`, identity.ErrLimit)
}

func TestVerify_TermsAndScalarBounds_AcceptExactLimits(t *testing.T) {
	node := asciiPin(t)
	terms := map[string]any{}
	for index := range identity.MaxTerms {
		terms[fmt.Sprintf("instrument-%03d", index)] = "TERMS_V1"
	}
	node["reconstruction"].(map[string]any)["instrumentTermsVersionByInstrument"] = terms
	if _, err := identity.Verify(boundaryPin(t, node)); err != nil {
		t.Fatalf("128 terms rejected: %v", err)
	}
	terms["extra-instrument"] = "TERMS_V1"
	assertFailure(t, boundaryPin(t, node), identity.ErrLimit)

	for _, character := range []string{"가", "😀"} {
		t.Run(character, func(t *testing.T) {
			node := asciiPin(t)
			normalizer := node["normalizer"].(map[string]any)
			normalizer["adapterVersion"] = strings.Repeat(character, identity.MaxScalars)
			if _, err := identity.Verify(boundaryPin(t, node)); err != nil {
				t.Fatalf("200 Unicode scalars rejected: %v", err)
			}
			normalizer["adapterVersion"] = strings.Repeat(character, identity.MaxScalars+1)
			assertFailure(t, boundaryPin(t, node), identity.ErrShape)
		})
	}

	node = asciiPin(t)
	reconstruction := node["reconstruction"].(map[string]any)
	reconstruction["instrumentTermsVersionByInstrument"] = map[string]any{strings.Repeat("가", identity.MaxScalars): "TERMS_V1"}
	if _, err := identity.Verify(boundaryPin(t, node)); err != nil {
		t.Fatalf("200-scalar instrument key rejected: %v", err)
	}
	reconstruction["instrumentTermsVersionByInstrument"] = map[string]any{strings.Repeat("가", identity.MaxScalars+1): "TERMS_V1"}
	assertFailure(t, boundaryPin(t, node), identity.ErrShape)

	// OpenAPI/Domain digest text is not a version ID with a 200-scalar limit.
	node = asciiPin(t)
	node["normalizer"].(map[string]any)["implementationDigest"] = strings.Repeat("d", 201)
	if _, err := identity.Verify(boundaryPin(t, node)); err != nil {
		t.Fatalf("bounded digest text was given a version-ID cap: %v", err)
	}
}

func TestVerify_MalformedAndWrongTypes_ReturnSafeFailures(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  string
		want error
	}{
		{"empty", "", identity.ErrJSON},
		{"incomplete-object", `{`, identity.ErrJSON},
		{"missing-value", `{"x":`, identity.ErrJSON},
		{"invalid-escape", `{"x":"\q"}`, identity.ErrJSON},
		{"invalid-hex", `{"x":"\uZZZZ"}`, identity.ErrJSON},
		{"array", `[]`, identity.ErrShape},
		{"number", `12`, identity.ErrShape},
		{"boolean", `true`, identity.ErrShape},
		{"null", `null`, identity.ErrShape},
		{"unknown-root", `{"unknown":"synthetic-private-value"}`, identity.ErrShape},
		{"lone-low", `{"x":"\udc00"}`, identity.ErrUnicode},
		{"high-followed-by-non-low", `{"x":"\ud800\u0041"}`, identity.ErrUnicode},
		{"escaped-astral-duplicate", `{"x":{"😀":"a","\ud83d\ude00":"b"}}`, identity.ErrDuplicateKey},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertFailure(t, test.raw, test.want)
			_, err := identity.Verify(test.raw)
			if strings.Contains(err.Error(), "synthetic-private-value") {
				t.Fatal("failure leaked input")
			}
		})
	}
}
