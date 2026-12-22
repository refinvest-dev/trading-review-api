// Package importpins decodes approved/stored pin metadata, never public request bodies.
package importpins

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

type versions struct {
	Normalizer struct {
		Dialects struct {
			Trade    string `json:"TRADE_HISTORY"`
			Position string `json:"POSITION_HISTORY"`
		} `json:"sourceDialectVersionsByArtifactRole"`
		Adapter    string `json:"adapterVersion"`
		Normalizer string `json:"normalizerVersion"`
		Canonical  string `json:"canonicalSchemaVersion"`
		Digest     string `json:"implementationDigest"`
		Hash       string `json:"versionSetHash"`
	} `json:"normalizer"`
	Reconstruction struct {
		Terms          map[string]string `json:"instrumentTermsVersionByInstrument"`
		Policy         string            `json:"reconstructionPolicyVersion"`
		Reconciliation string            `json:"reconciliationVersion"`
		Review         string            `json:"reviewUnitSchemaVersion"`
		Evidence       string            `json:"evidenceSchemaVersion"`
		Digest         string            `json:"implementationDigest"`
		Hash           string            `json:"versionSetHash"`
	} `json:"reconstruction"`
	Analytics *struct {
		Metrics  map[string]string `json:"metricDefinitionVersionsByMetricId"`
		Rules    string            `json:"findingRuleSetVersion"`
		Config   string            `json:"analysisConfigVersion"`
		Evidence string            `json:"evidenceSchemaVersion"`
		Digest   string            `json:"implementationDigest"`
		Hash     string            `json:"versionSetHash"`
	} `json:"analytics"`
	Hash string `json:"versionSetHash"`
}

// Decode preserves the exact JSON text. Registration/canonical hash approval belongs to the provider.
func Decode(policy importing.Policy, raw string) (pinport.Selection, error) {
	if !strictObject(raw) {
		return pinport.Selection{}, command.ErrIntegrity
	}

	var wire versions
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return pinport.Selection{}, command.ErrIntegrity
	}

	v := versionset.Versions{
		Normalizer: versionset.NormalizerVersions{
			TradeHistoryDialectVersion:    wire.Normalizer.Dialects.Trade,
			PositionHistoryDialectVersion: wire.Normalizer.Dialects.Position,
			AdapterVersion:                wire.Normalizer.Adapter,
			NormalizerVersion:             wire.Normalizer.Normalizer,
			CanonicalSchemaVersion:        wire.Normalizer.Canonical,
			ImplementationDigest:          wire.Normalizer.Digest,
			VersionSetHash:                wire.Normalizer.Hash,
		},
		Reconstruction: versionset.ReconstructionVersions{
			InstrumentTermsVersionByInstrument: wire.Reconstruction.Terms,
			ReconstructionPolicyVersion:        wire.Reconstruction.Policy,
			ReconciliationVersion:              wire.Reconstruction.Reconciliation,
			ReviewUnitSchemaVersion:            wire.Reconstruction.Review,
			EvidenceSchemaVersion:              wire.Reconstruction.Evidence,
			ImplementationDigest:               wire.Reconstruction.Digest,
			VersionSetHash:                     wire.Reconstruction.Hash,
		},
		VersionSetHash: wire.Hash,
	}
	if wire.Analytics != nil {
		v.Analytics = &versionset.AnalyticsVersions{
			MetricDefinitionVersionsByMetricID: wire.Analytics.Metrics,
			FindingRuleSetVersion:              wire.Analytics.Rules,
			AnalysisConfigVersion:              wire.Analytics.Config,
			EvidenceSchemaVersion:              wire.Analytics.Evidence,
			ImplementationDigest:               wire.Analytics.Digest,
			VersionSetHash:                     wire.Analytics.Hash,
		}
	}

	if !importing.ValidPins(policy, v) {
		return pinport.Selection{}, command.ErrIntegrity
	}

	return pinport.Selection{
		Policy:       policy,
		Versions:     v,
		VersionsJSON: raw,
	}, nil
}

func strictObject(raw string) bool {
	if !utf8.ValidString(raw) || !validEscapes(raw) {
		return false
	}

	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if !object(d, 0, "") {
		return false
	}

	_, err := d.Token()
	return err == io.EOF
}

// The fixed metadata schema has objects and scalars, no arrays or unbounded recursive structure.
func object(d *json.Decoder, depth int, path string) bool {
	if depth > 4 {
		return false
	}

	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}

	seen := map[string]bool{}

	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] || !allowed(path, name) {
			return false
		}

		seen[name] = true

		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return false
		}

		text := strings.TrimSpace(string(value))
		if strings.HasPrefix(text, "{") {
			child := json.NewDecoder(strings.NewReader(text))
			if !object(child, depth+1, path+"/"+name) {
				return false
			}
		} else if text != "null" && !strings.HasPrefix(text, "\"") {
			return false
		}
	}

	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

func allowed(path, name string) bool {
	var keys string

	switch path {
	case "":
		keys = "normalizer reconstruction analytics versionSetHash"
	case "/normalizer":
		keys = "sourceDialectVersionsByArtifactRole adapterVersion normalizerVersion canonicalSchemaVersion implementationDigest versionSetHash"
	case "/normalizer/sourceDialectVersionsByArtifactRole":
		keys = "TRADE_HISTORY POSITION_HISTORY"
	case "/reconstruction":
		keys = "instrumentTermsVersionByInstrument reconstructionPolicyVersion reconciliationVersion reviewUnitSchemaVersion evidenceSchemaVersion implementationDigest versionSetHash"
	case "/analytics":
		keys = "metricDefinitionVersionsByMetricId findingRuleSetVersion analysisConfigVersion evidenceSchemaVersion implementationDigest versionSetHash"
	case "/reconstruction/instrumentTermsVersionByInstrument", "/analytics/metricDefinitionVersionsByMetricId":
		return true
	default:
		return false
	}

	for _, key := range strings.Fields(keys) {
		if name == key {
			return true
		}
	}

	return false
}

// Validate escapes before encoding/json can replace lone surrogate code units.
func validEscapes(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}

		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}

		value, ok := hex4(raw, i+1)
		if !ok {
			return false
		}

		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}

		if i+2 >= len(raw) || raw[i+1:i+3] != "\\u" {
			return false
		}

		low, ok := hex4(raw, i+3)
		if !ok || low < 0xdc00 || low > 0xdfff {
			return false
		}

		i += 6
	}

	return true
}

func hex4(raw string, start int) (uint16, bool) {
	if start+4 > len(raw) {
		return 0, false
	}

	var result uint16

	for _, b := range []byte(raw[start : start+4]) {
		result <<= 4

		switch {
		case b >= '0' && b <= '9':
			result |= uint16(b - '0')
		case b >= 'a' && b <= 'f':
			result |= uint16(b - 'a' + 10)
		case b >= 'A' && b <= 'F':
			result |= uint16(b - 'A' + 10)
		default:
			return 0, false
		}
	}

	return result, true
}
