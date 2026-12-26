package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"regexp"
	"slices"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The values InternalAnalyticsVersionSet fixes.
const (
	findingRuleSetVersion = "TRADING_FINDING_RULES_DISABLED_V1"
	analysisConfigVersion = "ANALYSIS_CONFIG_V1"
)

// ExposureMetricID is the only Metric that has pairs.
const ExposureMetricID = "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS"

var (
	sha256Text = regexp.MustCompile(`^[0-9a-f]{64}$`)
	metricIDs  = []string{"ENTRY_WITHIN_WINDOW_AFTER_LOSS", ExposureMetricID,
		"WIN_LOSS_HOLDING_DURATION_DIFFERENCE"}
	membershipRoles = []string{"SUBJECT", "COMPARISON", "EXCLUDED", "RELATION_CANDIDATE", "RELATED_ENTRY",
		"PRIOR_BASELINE", "SELECTION_BOUNDARY"}
)

// MetricIDs are the Metrics every result has, in ascending order.
func MetricIDs() []string { return slices.Clone(metricIDs) }

// MembershipRoles are the roles a membership of a result can have.
func MembershipRoles() []string { return slices.Clone(membershipRoles) }

// VersionSetParams holds every value of an InternalAnalyticsVersionSet that is not fixed.
type VersionSetParams struct {
	MetricDefinitionVersions map[string]string
	EvidenceSchemaVersion    string
	ImplementationDigest     string
	// VersionSetHash is taken as received. ComputedHash is checked where a set is registered or admitted
	// (ADR-102); building the input uses the pinned value as it is.
	VersionSetHash string
}

// VersionSet is a well formed target VersionSet. Whether a deployment supports it is not judged here.
type VersionSet struct{ params VersionSetParams }

// IsSHA256 reports whether text is a lowercase hex SHA-256.
func IsSHA256(text string) bool { return sha256Text.MatchString(text) }

func NewVersionSet(p VersionSetParams) (VersionSet, error) {
	if len(p.MetricDefinitionVersions) != len(metricIDs) || p.EvidenceSchemaVersion == "" ||
		p.ImplementationDigest == "" || !sha256Text.MatchString(p.VersionSetHash) {
		return VersionSet{}, ErrInvalidVersionSet
	}
	for _, id := range metricIDs {
		if p.MetricDefinitionVersions[id] == "" {
			return VersionSet{}, ErrInvalidVersionSet
		}
	}

	p.MetricDefinitionVersions = maps.Clone(p.MetricDefinitionVersions)

	return VersionSet{params: p}, nil
}

// ParseVersionSet reads an InternalAnalyticsVersionSet with exactly its properties.
func ParseVersionSet(raw []byte) (VersionSet, error) {
	d := &document{failure: ErrInvalidVersionSet}
	root := d.object(raw, "metricDefinitionVersionsByMetricId", "findingRuleSetVersion", "analysisConfigVersion",
		"evidenceSchemaVersion", "implementationDigest", "versionSetHash")
	metrics := d.object(root["metricDefinitionVersionsByMetricId"], metricIDs...)

	d.fixed(root["findingRuleSetVersion"], findingRuleSetVersion)
	d.fixed(root["analysisConfigVersion"], analysisConfigVersion)

	params := VersionSetParams{
		MetricDefinitionVersions: make(map[string]string, len(metricIDs)),
		EvidenceSchemaVersion:    d.text(root["evidenceSchemaVersion"]),
		ImplementationDigest:     d.text(root["implementationDigest"]),
		VersionSetHash:           d.text(root["versionSetHash"]),
	}
	for _, id := range metricIDs {
		params.MetricDefinitionVersions[id] = d.text(metrics[id])
	}
	if d.err != nil {
		return VersionSet{}, d.err
	}

	return NewVersionSet(params)
}

// DeclaredHash is the versionSetHash the set was built with.
func (v VersionSet) DeclaredHash() string { return v.params.VersionSetHash }

// CanonicalJSON is the whole set as canonical JSON.
func (v VersionSet) CanonicalJSON() ([]byte, error) {
	raw, err := canonicaljson.Marshal(v.Wire())
	if err != nil {
		return nil, ErrInvalidVersionSet
	}
	return raw, nil
}

// ComputedHash is analyticsVersionSetHash: the SHA-256 of the canonical set without its own
// versionSetHash (ADR-102).
func (v VersionSet) ComputedHash() (string, error) {
	wire := v.Wire()
	delete(wire, "versionSetHash")

	raw, err := canonicaljson.Marshal(wire)
	if err != nil {
		return "", ErrInvalidVersionSet
	}
	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:]), nil
}

// Wire is the set as the JSON object it is hashed and stored as.
func (v VersionSet) Wire() map[string]any {
	metrics := make(map[string]any, len(v.params.MetricDefinitionVersions))
	for id, version := range v.params.MetricDefinitionVersions {
		metrics[id] = version
	}
	return map[string]any{
		"metricDefinitionVersionsByMetricId": metrics,
		"findingRuleSetVersion":              findingRuleSetVersion,
		"analysisConfigVersion":              analysisConfigVersion,
		"evidenceSchemaVersion":              v.params.EvidenceSchemaVersion,
		"implementationDigest":               v.params.ImplementationDigest,
		"versionSetHash":                     v.params.VersionSetHash,
	}
}

// Definitions are the pinned versions of the Metric definitions by Metric ID.
func (v VersionSet) Definitions() map[string]string {
	return maps.Clone(v.params.MetricDefinitionVersions)
}
