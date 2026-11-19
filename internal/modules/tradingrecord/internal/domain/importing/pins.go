package importing

import (
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Policy is an explicit immutable policy selection; no current/default is supplied here.
type Policy struct {
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
}

// Versions retains the complete typed creation pin, including optional Analytics metadata.
// Structural validation is not registry approval, hash recomputation or executable availability.
type Versions struct {
	Normalizer     NormalizerVersions
	Reconstruction ReconstructionVersions
	Analytics      *AnalyticsVersions
	VersionSetHash string
}

type NormalizerVersions struct {
	TradeHistoryDialectVersion    string
	PositionHistoryDialectVersion string
	AdapterVersion                string
	NormalizerVersion             string
	CanonicalSchemaVersion        string
	ImplementationDigest          string
	VersionSetHash                string
}

type ReconstructionVersions struct {
	InstrumentTermsVersionByInstrument map[string]string
	ReconstructionPolicyVersion        string
	ReconciliationVersion              string
	ReviewUnitSchemaVersion            string
	EvidenceSchemaVersion              string
	ImplementationDigest               string
	VersionSetHash                     string
}

type AnalyticsVersions struct {
	MetricDefinitionVersionsByMetricID map[string]string
	FindingRuleSetVersion              string
	AnalysisConfigVersion              string
	EvidenceSchemaVersion              string
	ImplementationDigest               string
	VersionSetHash                     string
}

// ValidPins validates structure only; registration/hash approval belongs to the provider.
func ValidPins(policy Policy, versions Versions) bool {
	return policy.valid() && versions.valid()
}

func (p Policy) valid() bool {
	return validVersion(p.DataPolicyVersion) &&
		validVersion(p.RetentionPolicy) &&
		validVersion(p.MaskingPolicyVersion) &&
		p.EvidenceRetention == "BOOK_LIFECYCLE" &&
		validVersion(p.DeletionPolicyVersion)
}

func (v Versions) valid() bool {
	return v.Normalizer.valid() &&
		v.Reconstruction.valid() &&
		(v.Analytics == nil || v.Analytics.valid()) &&
		validHash(v.VersionSetHash)
}

func (v NormalizerVersions) valid() bool {
	return validVersion(v.TradeHistoryDialectVersion) &&
		validVersion(v.PositionHistoryDialectVersion) &&
		validVersion(v.AdapterVersion) &&
		validVersion(v.NormalizerVersion) &&
		validVersion(v.CanonicalSchemaVersion) &&
		validExactText(v.ImplementationDigest) &&
		validHash(v.VersionSetHash)
}

func (v ReconstructionVersions) valid() bool {
	// An explicitly empty terms map is allowed before instruments are known.
	// Actual terms support/compatibility must be established by the pin provider.
	if v.InstrumentTermsVersionByInstrument == nil {
		return false
	}

	for instrument, version := range v.InstrumentTermsVersionByInstrument {
		if !validText(instrument) || !validVersion(version) {
			return false
		}
	}

	return validVersion(v.ReconstructionPolicyVersion) &&
		validVersion(v.ReconciliationVersion) &&
		validVersion(v.ReviewUnitSchemaVersion) &&
		validVersion(v.EvidenceSchemaVersion) &&
		validExactText(v.ImplementationDigest) &&
		validHash(v.VersionSetHash)
}

func (v AnalyticsVersions) valid() bool {
	for _, metric := range []string{
		"ENTRY_WITHIN_WINDOW_AFTER_LOSS",
		"INITIAL_EXPOSURE_CHANGE_AFTER_LOSS",
		"WIN_LOSS_HOLDING_DURATION_DIFFERENCE",
	} {
		if !validVersion(v.MetricDefinitionVersionsByMetricID[metric]) {
			return false
		}
	}

	for metric, version := range v.MetricDefinitionVersionsByMetricID {
		if !validText(metric) || !validVersion(version) {
			return false
		}
	}

	return validVersion(v.FindingRuleSetVersion) &&
		validVersion(v.AnalysisConfigVersion) &&
		validVersion(v.EvidenceSchemaVersion) &&
		validExactText(v.ImplementationDigest) &&
		validHash(v.VersionSetHash)
}

func validVersion(value string) bool {
	return validExactText(value) && utf8.RuneCountInString(value) <= 200
}

func validExactText(value string) bool {
	return validText(value) &&
		!strings.EqualFold(value, "latest") &&
		!strings.EqualFold(value, "current")
}

func validText(value string) bool {
	if value == "" || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return false
	}

	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}

	return true
}

func validHash(value string) bool {
	if len(value) != 64 {
		return false
	}

	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}

	return true
}

func cloneVersions(value Versions) Versions {
	terms := value.Reconstruction.InstrumentTermsVersionByInstrument
	value.Reconstruction.InstrumentTermsVersionByInstrument = maps.Clone(terms)

	if value.Analytics != nil {
		analytics := *value.Analytics
		analytics.MetricDefinitionVersionsByMetricID = maps.Clone(analytics.MetricDefinitionVersionsByMetricID)
		value.Analytics = &analytics
	}

	return value
}
