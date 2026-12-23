package normalizationrun

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// The expected values below were produced by executing Core's compiled NormalizationInputCanonicalizer and
// NormalizationInputFingerprint (core-api build of 2026-12) on these exact inputs. They are not re-derived here.

const (
	vectorInputSetHash = "1122481b2c208afc1cae751f952f1b9a670f446f404d42c1e581a3b83f25552e"
	vectorRunID        = "11111111-2222-4333-8444-555555555555"
	vectorToken        = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
)

func sha(text string) string { return strings.Repeat(text, 64) }

func wire(book, session, tradeID, positionID string, terms map[string]any) map[string]any {
	return map[string]any{
		"hashSpecificationVersion": InputHashV1,
		"tradingBookId":            book,
		"sourceImportSessionIds":   []any{session},
		"artifactsByRole": map[string]any{
			"POSITION_HISTORY": map[string]any{"artifactId": positionID, "sha256": sha("b")},
			"TRADE_HISTORY":    map[string]any{"artifactId": tradeID, "sha256": sha("a")},
		},
		"sourceTimezone":       "Asia/Seoul",
		"reviewTimezone":       "UTC",
		"declaredProduct":      map[string]any{"venue": "BINANCE", "productFamily": "LINEAR_PERPETUAL", "settlementAsset": "USDT"},
		"declaredPositionMode": "ONE_WAY",
		"targetVersionSet": map[string]any{
			"normalizer": map[string]any{
				"sourceDialectVersionsByArtifactRole": map[string]any{"TRADE_HISTORY": "TRADE_V1", "POSITION_HISTORY": "POSITION_V1"},
				"adapterVersion":                      "ADAPTER_V1", "normalizerVersion": "NORMALIZER_V1",
				"canonicalSchemaVersion": "CANONICAL_V1", "implementationDigest": "digest-normalizer-example",
				"versionSetHash": sha("c"),
			},
			"reconstruction": map[string]any{
				"instrumentTermsVersionByInstrument": terms,
				"reconstructionPolicyVersion":        "RECONSTRUCTION_V1", "reconciliationVersion": "RECONCILIATION_V1",
				"reviewUnitSchemaVersion": "REVIEW_UNIT_V1", "evidenceSchemaVersion": "EVIDENCE_V1",
				"implementationDigest": "digest-reconstruction-example", "versionSetHash": sha("d"),
			},
			"versionSetHash": sha("e"),
		},
	}
}

func hashOf(t *testing.T, value map[string]any) string {
	t.Helper()
	text, err := canonical(value)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(text)
	return hex.EncodeToString(digest[:])
}

func TestCanonicalMatchesContextFixtureHash(t *testing.T) {
	value := wire("book-example", "session-example", "artifact-trade-example", "artifact-position-example",
		map[string]any{"instrument-example": "TERMS_V1"})
	if got := hashOf(t, value); got != vectorInputSetHash {
		t.Fatalf("context fixture hash changed: %s", got)
	}
}

func TestCanonicalOrdersUTF16AndEscapesLikeCore(t *testing.T) {
	// U+10000 sorts before U+E000 in UTF-16 code units, and only required characters are escaped.
	value := wire("book-example", "session-example", "artifact-trade-example", "synthetic/\U0001F512\n\t<>& \u007f",
		map[string]any{"": "TERMS_V1", "\U00010000": "TERMS_V1", "a\"b\\c": "TERMS_V2"})
	value["artifactsByRole"].(map[string]any)["TRADE_HISTORY"].(map[string]any)["sha256"] = sha("a")
	if got := hashOf(t, value); got != "83991af5f3139605b688c5ce53845597d980cd99468a9af524efe526d4396e30" {
		t.Fatalf("unicode vector changed: %s", got)
	}
	text, err := canonical(map[string]any{"": "x", "\U00010000": "y"})
	if err != nil || string(text) != "{\"\U00010000\":\"y\",\"\":\"x\"}" {
		t.Fatalf("keys must follow UTF-16 order: %q %v", text, err)
	}
}

func TestCanonicalRejectsUnsupportedValues(t *testing.T) {
	for name, value := range map[string]any{
		"invalid utf-8": "\xff", "float": 1.5, "nil": nil, "bool": true, "int": 7,
		"invalid key": map[string]any{"\xff": "x"}, "nested": []any{map[string]any{"a": nil}},
	} {
		if _, err := canonical(value); err == nil {
			t.Errorf("%s was encoded", name)
		}
	}
}

func typedVersions() versionset.Versions {
	return versionset.Versions{
		Normalizer: versionset.NormalizerVersions{
			TradeHistoryDialectVersion: "TRADE_V1", PositionHistoryDialectVersion: "POSITION_V1",
			AdapterVersion: "ADAPTER_V1", NormalizerVersion: "NORMALIZER_V1", CanonicalSchemaVersion: "CANONICAL_V1",
			ImplementationDigest: "digest-normalizer-example", VersionSetHash: sha("c"),
		},
		Reconstruction: versionset.ReconstructionVersions{
			InstrumentTermsVersionByInstrument: map[string]string{"ETHUSDT": "TERMS_V2", "BTCUSDT": "TERMS_V1"},
			ReconstructionPolicyVersion:        "RECONSTRUCTION_V1", ReconciliationVersion: "RECONCILIATION_V1",
			ReviewUnitSchemaVersion: "REVIEW_UNIT_V1", EvidenceSchemaVersion: "EVIDENCE_V1",
			ImplementationDigest: "digest-reconstruction-example", VersionSetHash: sha("d"),
		},
		Analytics: &versionset.AnalyticsVersions{
			MetricDefinitionVersionsByMetricID: map[string]string{"X": "Y"}, FindingRuleSetVersion: "F",
			AnalysisConfigVersion: "A", EvidenceSchemaVersion: "E", ImplementationDigest: "I", VersionSetHash: sha("f"),
		},
		VersionSetHash: sha("e"),
	}
}

func typedInput() IdentityInput {
	return IdentityInput{
		BookID: 1000000000000000001, SessionID: 1000000000000000002,
		Trade:          ArtifactRef{ID: 1000000000000000003, SHA256: sha("a")},
		Position:       ArtifactRef{ID: 1000000000000000004, SHA256: sha("b")},
		SourceTimezone: "Asia/Seoul", ReviewTimezone: "UTC",
		Venue: "BINANCE", ProductFamily: "LINEAR_PERPETUAL", SettlementAsset: "USDT", PositionMode: "ONE_WAY",
		Versions: typedVersions(),
	}
}

func TestIdentityMatchesCoreAndIgnoresAnalytics(t *testing.T) {
	identity, err := NewIdentity(typedInput())
	if err != nil {
		t.Fatal(err)
	}
	if identity.InputSetHash() != "e09663a12d40f13fc2734b9af569ce85e863eb5d5a64797a6c66c304eeaab334" {
		t.Fatalf("typed identity hash changed: %s", identity.InputSetHash())
	}
	if identity.VersionSetHash() != sha("e") || strings.Contains(identity.CanonicalJSON(), "analytics") {
		t.Fatal("the composite hash is kept and Analytics stays out of the identity")
	}
	digest := sha256.Sum256([]byte(identity.CanonicalJSON()))
	if hex.EncodeToString(digest[:]) != identity.InputSetHash() {
		t.Fatal("the stored canonical text must hash to the stored fingerprint")
	}
}

func TestIdentityRejectsUnsupportedInput(t *testing.T) {
	for name, change := range map[string]func(*IdentityInput){
		"book":          func(i *IdentityInput) { i.BookID = 0 },
		"session":       func(i *IdentityInput) { i.SessionID = -1 },
		"same artifact": func(i *IdentityInput) { i.Position.ID = i.Trade.ID },
		"upper hash":    func(i *IdentityInput) { i.Trade.SHA256 = strings.ToUpper(sha("a")) },
		"short hash":    func(i *IdentityInput) { i.Position.SHA256 = "abc" },
		"venue":         func(i *IdentityInput) { i.Venue = "OTHER" },
		"product":       func(i *IdentityInput) { i.ProductFamily = "SPOT" },
		"asset":         func(i *IdentityInput) { i.SettlementAsset = "USD" },
		"mode":          func(i *IdentityInput) { i.PositionMode = "HEDGE" },
		"source zone":   func(i *IdentityInput) { i.SourceTimezone = "Mars/Base" },
		"review zone":   func(i *IdentityInput) { i.ReviewTimezone = "" },
		"version hash":  func(i *IdentityInput) { i.Versions.VersionSetHash = "x" },
		"terms nil":     func(i *IdentityInput) { i.Versions.Reconstruction.InstrumentTermsVersionByInstrument = nil },
		"terms empty": func(i *IdentityInput) {
			i.Versions.Reconstruction.InstrumentTermsVersionByInstrument = map[string]string{"A": ""}
		},
		"dialect":      func(i *IdentityInput) { i.Versions.Normalizer.TradeHistoryDialectVersion = "" },
		"invalid utf8": func(i *IdentityInput) { i.Versions.Normalizer.AdapterVersion = "\xff" },
	} {
		input := typedInput()
		change(&input)
		if _, err := NewIdentity(input); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	input := typedInput()
	input.Versions.Reconstruction.InstrumentTermsVersionByInstrument = map[string]string{}
	if _, err := NewIdentity(input); err != nil {
		t.Fatal("an explicitly empty terms map is a valid pin")
	}
}

func TestKeysMatchCore(t *testing.T) {
	logical, err := LogicalKey(7, vectorInputSetHash, 0, ResultPinV1)
	if err != nil || logical != "961f41bf36669ae8c0a31582d8ac3694f166f632b972137ae4d8b632f16fbffd" {
		t.Fatalf("logical key: %s %v", logical, err)
	}
	max, _ := LogicalKey(9223372036854775807, vectorInputSetHash, 3, ResultPinV1)
	if max != "0216e1e7ef0655821ae06e668b26c572b6657a824648dbe1af74f4af9934ed26" {
		t.Fatalf("logical key at the int64 bound: %s", max)
	}

	compute, err := ComputeKey(vectorRunID, logical, vectorToken, sha("e"), 0)
	if err != nil || compute != "611407f06594e46c24b6ef58296fbb2550803a6f924bc02c7f597ee99abbffbd" {
		t.Fatalf("compute key: %s %v", compute, err)
	}
	generation, _ := ComputeKey(vectorRunID, logical, vectorToken, sha("e"), 3)
	if generation != "81f89562b2e7789e33e24dd15f5bdb1784939c142a9a7e5e552df3819779a734" {
		t.Fatalf("compute key generation: %s", generation)
	}
}

func TestKeysRejectInvalidParts(t *testing.T) {
	if _, err := LogicalKey(0, vectorInputSetHash, 0, ResultPinV1); err == nil {
		t.Error("owner 0 was accepted")
	}
	if _, err := LogicalKey(1, vectorInputSetHash, -1, ResultPinV1); err == nil {
		t.Error("negative generation was accepted")
	}
	if _, err := LogicalKey(1, vectorInputSetHash, 0, ResultPin{SchemaVersion: "TRADING_NORMALIZATION_RESULT_V1", HashSpecificationVersion: "TRADING_NORMALIZATION_RESULT_HASH_V2"}); err == nil {
		t.Error("an unsupported result pair was accepted")
	}
	if _, err := ComputeKey("not-a-uuid", vectorInputSetHash, vectorToken, sha("e"), 0); err == nil {
		t.Error("a malformed run ID was accepted")
	}
	if _, err := ComputeKey(vectorRunID, vectorInputSetHash, "A"+vectorToken[1:], sha("e"), 0); err == nil {
		t.Error("an upper-case token was accepted")
	}
}

func TestFingerprintMatchesCore(t *testing.T) {
	for _, tc := range []struct {
		session int64
		target  string
		want    string
	}{
		{1234567890, "", "f4bcb37282d51f43ebd98de776037e1b401502b341563652365b453d911ff4cb"},
		{1234567890, "{\"a\":\"한글\"}", "cf79efac1bd1694dba3ce677f3d523e6da898ddd163f09e4491502c7a994025f"},
	} {
		if got := ValidateFingerprint(tc.session, tc.target); got != tc.want {
			t.Errorf("fingerprint of %q: %s", tc.target, got)
		}
	}
	if ValidateFingerprint(1, "") == ValidateFingerprint(1, "{}") {
		t.Fatal("an omitted target and an explicit one must not share a fingerprint")
	}
}
