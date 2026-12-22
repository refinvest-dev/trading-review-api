// Package versionset owns the typed version pins that Import fixes and normalization hashes.
package versionset

import (
	"maps"
	"strings"
	"unicode"
	"unicode/utf8"
)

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

// Valid checks structure only; registration and hash approval belong to the provider.
func (v Versions) Valid() bool {
	return v.Normalizer.valid() &&
		v.Reconstruction.valid() &&
		(v.Analytics == nil || v.Analytics.valid()) &&
		validHash(v.VersionSetHash)
}

func (v NormalizerVersions) valid() bool {
	return ValidVersion(v.TradeHistoryDialectVersion) &&
		ValidVersion(v.PositionHistoryDialectVersion) &&
		ValidVersion(v.AdapterVersion) &&
		ValidVersion(v.NormalizerVersion) &&
		ValidVersion(v.CanonicalSchemaVersion) &&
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
		if !validText(instrument) || !ValidVersion(version) {
			return false
		}
	}

	return ValidVersion(v.ReconstructionPolicyVersion) &&
		ValidVersion(v.ReconciliationVersion) &&
		ValidVersion(v.ReviewUnitSchemaVersion) &&
		ValidVersion(v.EvidenceSchemaVersion) &&
		validExactText(v.ImplementationDigest) &&
		validHash(v.VersionSetHash)
}

func (v AnalyticsVersions) valid() bool {
	for _, metric := range []string{
		"ENTRY_WITHIN_WINDOW_AFTER_LOSS",
		"INITIAL_EXPOSURE_CHANGE_AFTER_LOSS",
		"WIN_LOSS_HOLDING_DURATION_DIFFERENCE",
	} {
		if !ValidVersion(v.MetricDefinitionVersionsByMetricID[metric]) {
			return false
		}
	}

	for metric, version := range v.MetricDefinitionVersionsByMetricID {
		if !validText(metric) || !ValidVersion(version) {
			return false
		}
	}

	return ValidVersion(v.FindingRuleSetVersion) &&
		ValidVersion(v.AnalysisConfigVersion) &&
		ValidVersion(v.EvidenceSchemaVersion) &&
		validExactText(v.ImplementationDigest) &&
		validHash(v.VersionSetHash)
}

// ValidVersion checks one version identifier. Moving names such as latest are not pins.
func ValidVersion(value string) bool {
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

// Clone detaches the maps and optional Analytics pins from the caller's value.
func Clone(value Versions) Versions {
	terms := value.Reconstruction.InstrumentTermsVersionByInstrument
	value.Reconstruction.InstrumentTermsVersionByInstrument = maps.Clone(terms)

	if value.Analytics != nil {
		analytics := *value.Analytics
		analytics.MetricDefinitionVersionsByMetricID = maps.Clone(analytics.MetricDefinitionVersionsByMetricID)
		value.Analytics = &analytics
	}

	return value
}
