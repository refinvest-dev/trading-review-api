// Package domain owns the ADR-069 identity of an analysis input: the hash over the AnalysisConfig, the
// target VersionSet and the two input files. It has no SQL, HTTP or clock.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"unicode/utf8"

	shared "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

var ErrInvalidIdentity = errors.New("invalid analytics input identity")

const (
	hashSpecification = "TRADING_ANALYTICS_INPUT_HASH_V1"

	LedgerMediaType   = "application/vnd.refinvest.trading-analysis-input.v1+json"
	ManifestMediaType = "application/vnd.refinvest.trading-reconciliation-manifest.v1+json"
)

var capabilities = []string{"CLOSED_OUTCOME", "INITIAL_EXPOSURE", "MAX_EXPOSURE", "POSITION_INCREASES", "FEES",
	"FUNDING_PAYMENTS", "MARKET_PRICE_PATH", "VENUE_REPORTED_PNL", "POSITION_MODE_USER_DECLARED",
	"POSITION_MODE_OBSERVED_COMPATIBLE", "VENUE_POSITION_SUMMARY", "EXECUTION_ORIGIN_KNOWN",
	"STABLE_EPISODE_TIME"}

// ArtifactContent is the content identity of one input file. A locator or expiry is never part of it.
type ArtifactContent struct {
	CoreReferenceID string
	ByteSize        int64
	SHA256          string
}

// IdentityParams is exactly the root of AnalyticsInputIdentityV1.
type IdentityParams struct {
	LedgerRevisionID       string
	LedgerRevisionContent  ArtifactContent
	ReconciliationManifest ArtifactContent
	ManifestHash           string
	LedgerContentHash      string
	Config                 shared.Config
	TargetVersionSet       shared.VersionSet
	// Capabilities is deduplicated and sorted by wire value in the identity.
	Capabilities []string
}

// Identity is a valid AnalyticsInputIdentityV1.
type Identity struct {
	canonical    []byte
	hash         string
	capabilities []string
}

func NewIdentity(p IdentityParams) (Identity, error) {
	if !ValidReference(p.LedgerRevisionID) || !p.LedgerRevisionContent.valid() || !p.ReconciliationManifest.valid() ||
		!shared.IsSHA256(p.ManifestHash) || !shared.IsSHA256(p.LedgerContentHash) ||
		p.Config.Hash() == "" || p.TargetVersionSet.DeclaredHash() == "" {
		return Identity{}, ErrInvalidIdentity
	}

	snapshot := slices.Clone(p.Capabilities)
	slices.Sort(snapshot)
	snapshot = slices.Compact(snapshot)
	listed := make([]any, len(snapshot))
	for i, capability := range snapshot {
		if !slices.Contains(capabilities, capability) {
			return Identity{}, ErrInvalidIdentity
		}
		listed[i] = capability
	}

	manifest := p.ReconciliationManifest.wire(ManifestMediaType)
	manifest["manifestHash"] = p.ManifestHash
	raw, err := canonicaljson.Marshal(map[string]any{
		"hashSpecificationVersion": hashSpecification,
		"ledgerRevisionId":         p.LedgerRevisionID,
		"ledgerRevisionContent":    p.LedgerRevisionContent.wire(LedgerMediaType),
		"reconciliationManifest":   manifest,
		"ledgerContentHash":        p.LedgerContentHash,
		"analysisConfigHash":       p.Config.Hash(),
		"targetVersionSet":         p.TargetVersionSet.Wire(),
		"capabilitySnapshot":       listed,
	})
	if err != nil {
		return Identity{}, ErrInvalidIdentity
	}
	sum := sha256.Sum256(raw)

	return Identity{canonical: raw, hash: hex.EncodeToString(sum[:]), capabilities: snapshot}, nil
}

// CanonicalJSON is the text analysisInputHash is computed over.
func (i Identity) CanonicalJSON() []byte { return append([]byte(nil), i.canonical...) }

// Hash is analysisInputHash.
func (i Identity) Hash() string { return i.hash }

func (i Identity) Capabilities() []string { return slices.Clone(i.capabilities) }

// ValidReference reports whether text can name a Revision or an input file.
func ValidReference(text string) bool { return text != "" && utf8.ValidString(text) }

func (a ArtifactContent) valid() bool {
	return ValidReference(a.CoreReferenceID) && a.ByteSize > 0 && a.ByteSize <= canonicaljson.MaxSafeInteger &&
		shared.IsSHA256(a.SHA256)
}

func (a ArtifactContent) wire(mediaType string) map[string]any {
	return map[string]any{
		"coreReferenceId": a.CoreReferenceID, "mediaType": mediaType,
		"byteSize": shared.Number(a.ByteSize), "sha256": a.SHA256,
	}
}
