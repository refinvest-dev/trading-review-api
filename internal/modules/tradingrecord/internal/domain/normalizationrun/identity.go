package normalizationrun

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
	"github.com/refinvest-dev/trading-review-api/internal/platform/ianazone"
	"strconv"
)

const (
	InputHashV1 = "TRADING_INPUT_SET_HASH_V1"

	venue           = "BINANCE"
	productFamily   = "LINEAR_PERPETUAL"
	settlementAsset = "USDT"
	positionMode    = "ONE_WAY"
)

// ErrUnsupported means the declared input cannot be expressed as a V1 identity.
var ErrUnsupported = errorString("normalization input is not a supported V1 identity")

type errorString string

func (e errorString) Error() string { return string(e) }

type ArtifactRef struct {
	ID     int64
	SHA256 string
}

type IdentityInput struct {
	BookID, SessionID                                   int64
	Trade, Position                                     ArtifactRef
	SourceTimezone, ReviewTimezone                      string
	Venue, ProductFamily, SettlementAsset, PositionMode string
	Versions                                            versionset.Versions
}

// Identity is the validated ADR-065 V1 logical input. Grants, attempts and deletion state are not part of it.
type Identity struct {
	canonical      []byte
	hash           string
	versionSetHash string
}

func NewIdentity(in IdentityInput) (Identity, error) {
	if in.BookID <= 0 || in.SessionID <= 0 || in.Trade.ID <= 0 || in.Position.ID <= 0 || in.Trade.ID == in.Position.ID ||
		!lowerSHA(in.Trade.SHA256) || !lowerSHA(in.Position.SHA256) {
		return Identity{}, ErrUnsupported
	}
	if in.Venue != venue || in.ProductFamily != productFamily || in.SettlementAsset != settlementAsset || in.PositionMode != positionMode {
		return Identity{}, ErrUnsupported
	}
	if !ianazone.Valid(in.SourceTimezone) || !ianazone.Valid(in.ReviewTimezone) {
		return Identity{}, ErrUnsupported
	}

	target, ok := targetWire(in.Versions)
	if !ok {
		return Identity{}, ErrUnsupported
	}
	wire := map[string]any{
		"hashSpecificationVersion": InputHashV1,
		"tradingBookId":            strconv.FormatInt(in.BookID, 10),
		"sourceImportSessionIds":   []any{strconv.FormatInt(in.SessionID, 10)},
		"artifactsByRole": map[string]any{
			rawartifact.TradeHistoryRole:    artifactWire(in.Trade),
			rawartifact.PositionHistoryRole: artifactWire(in.Position),
		},
		"sourceTimezone":       in.SourceTimezone,
		"reviewTimezone":       in.ReviewTimezone,
		"declaredProduct":      map[string]any{"venue": in.Venue, "productFamily": in.ProductFamily, "settlementAsset": in.SettlementAsset},
		"declaredPositionMode": in.PositionMode,
		"targetVersionSet":     target,
	}
	text, err := canonical(wire)
	if err != nil {
		return Identity{}, ErrUnsupported
	}
	digest := sha256.Sum256(text)
	return Identity{canonical: text, hash: hex.EncodeToString(digest[:]), versionSetHash: in.Versions.VersionSetHash}, nil
}

// CanonicalJSON is the exact text stored as input_identity_json.
func (i Identity) CanonicalJSON() string { return string(i.canonical) }

// InputSetHash is the V1 inputSetHash (the Run's input_fingerprint).
func (i Identity) InputSetHash() string { return i.hash }

// VersionSetHash is the composite hash the dispatch key binds to.
func (i Identity) VersionSetHash() string { return i.versionSetHash }

func artifactWire(ref ArtifactRef) map[string]any {
	return map[string]any{"artifactId": strconv.FormatInt(ref.ID, 10), "sha256": ref.SHA256}
}

// targetWire omits Analytics: normalization identity never includes it even when the Session pin does.
func targetWire(v versionset.Versions) (map[string]any, bool) {
	n, r := v.Normalizer, v.Reconstruction
	terms := make(map[string]any, len(r.InstrumentTermsVersionByInstrument))
	for instrument, version := range r.InstrumentTermsVersionByInstrument {
		if instrument == "" || version == "" {
			return nil, false
		}
		terms[instrument] = version
	}
	required := []string{
		n.TradeHistoryDialectVersion, n.PositionHistoryDialectVersion, n.AdapterVersion, n.NormalizerVersion,
		n.CanonicalSchemaVersion, n.ImplementationDigest, r.ReconstructionPolicyVersion, r.ReconciliationVersion,
		r.ReviewUnitSchemaVersion, r.EvidenceSchemaVersion, r.ImplementationDigest,
	}
	for _, value := range required {
		if value == "" {
			return nil, false
		}
	}
	if r.InstrumentTermsVersionByInstrument == nil ||
		!lowerSHA(n.VersionSetHash) || !lowerSHA(r.VersionSetHash) || !lowerSHA(v.VersionSetHash) {
		return nil, false
	}
	return map[string]any{
		"normalizer": map[string]any{
			"sourceDialectVersionsByArtifactRole": map[string]any{
				rawartifact.TradeHistoryRole:    n.TradeHistoryDialectVersion,
				rawartifact.PositionHistoryRole: n.PositionHistoryDialectVersion,
			},
			"adapterVersion":         n.AdapterVersion,
			"normalizerVersion":      n.NormalizerVersion,
			"canonicalSchemaVersion": n.CanonicalSchemaVersion,
			"implementationDigest":   n.ImplementationDigest,
			"versionSetHash":         n.VersionSetHash,
		},
		"reconstruction": map[string]any{
			"instrumentTermsVersionByInstrument": terms,
			"reconstructionPolicyVersion":        r.ReconstructionPolicyVersion,
			"reconciliationVersion":              r.ReconciliationVersion,
			"reviewUnitSchemaVersion":            r.ReviewUnitSchemaVersion,
			"evidenceSchemaVersion":              r.EvidenceSchemaVersion,
			"implementationDigest":               r.ImplementationDigest,
			"versionSetHash":                     r.VersionSetHash,
		},
		"versionSetHash": v.VersionSetHash,
	}, true
}

func lowerSHA(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := range len(value) {
		if c := value[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
