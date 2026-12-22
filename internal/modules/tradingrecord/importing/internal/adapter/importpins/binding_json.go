package importpins

import (
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/port/importpins"
)

// These projections check selected binding, not the complete V1 Schema or trust.
type bindingManifest struct {
	Version  int               `json:"schemaVersion"`
	ID       string            `json:"manifestID"`
	Default  string            `json:"defaultProfileID"`
	Bindings map[string]string `json:"policyBindings"`
	Profiles []bindingProfile  `json:"profiles"`
}

type bindingProfile struct {
	ID       string            `json:"profileID"`
	Policy   map[string]string `json:"policy"`
	RawPin   string            `json:"versionSetJSON"`
	Evidence string            `json:"approvalEvidenceSha256"`
}

type bindingEvidence struct {
	Version int               `json:"schemaVersion"`
	ID      string            `json:"evidenceID"`
	Profile string            `json:"profileID"`
	Rule    string            `json:"pinHashSpecificationVersion"`
	Policy  map[string]string `json:"policy"`
	RawPin  string            `json:"versionSetJSON"`
	Terms   struct {
		ID  string `json:"snapshotID"`
		SHA string `json:"sha256"`
	} `json:"termsSnapshot"`
	Builds struct {
		Producer string `json:"producerArtifactSha256"`
		Reader   string `json:"readerArtifactSha256"`
		Compute  string `json:"computeArtifactSha256"`
	} `json:"buildBindings"`
	Report string `json:"supportReportSha256"`
}

type bindingTerms struct {
	Version int    `json:"schemaVersion"`
	ID      string `json:"snapshotID"`
	Scope   struct {
		Venue   string `json:"venue"`
		Product string `json:"productFamily"`
		Mode    string `json:"positionMode"`
	} `json:"scope"`
	Instruments []struct {
		ID         string `json:"instrumentId"`
		Symbol     string `json:"venueSymbol"`
		Asset      string `json:"settlementAsset"`
		Step       string `json:"quantityStep"`
		Tick       string `json:"priceTick"`
		Multiplier string `json:"contractMultiplier"`
		Precision  int    `json:"settlementPrecision"`
		Version    string `json:"instrumentTermsVersion"`
	} `json:"instruments"`
}

func decodeBinding(kind, raw string, limit int, target any) error {
	if !utf8.ValidString(raw) || strings.HasPrefix(raw, "\ufeff") || !validEscapes(raw) {
		return pinport.ErrBinding
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := bindingValue(d, kind, 1, limit); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return pinport.ErrBinding
	}
	d = json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return pinport.ErrBinding
	}
	return nil
}

func bindingValue(d *json.Decoder, path string, depth, limit int) error {
	token, err := d.Token()
	if err != nil {
		return pinport.ErrBinding
	}
	start, container := token.(json.Delim)
	if !container {
		return nil
	}
	if depth > limit {
		return pinport.ErrBudget
	}
	switch start {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] || !bindingKey(path, name) {
				return pinport.ErrBinding
			}
			seen[name] = true
			if err := bindingValue(d, path+"/"+name, depth+1, limit); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return pinport.ErrBinding
		}
		return nil
	case '[':
		for d.More() {
			if err := bindingValue(d, path+"/[]", depth+1, limit); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return pinport.ErrBinding
		}
		return nil
	default:
		return pinport.ErrBinding
	}
}

func bindingKey(path, name string) bool {
	var allowed string
	switch path {
	case "manifest":
		allowed = "schemaVersion manifestID defaultProfileID policyBindings profiles"
	case "manifest/profiles/[]":
		allowed = "profileID policy versionSetJSON approvalEvidenceSha256"
	case "evidence":
		allowed = "schemaVersion evidenceID profileID pinHashSpecificationVersion policy versionSetJSON termsSnapshot buildBindings supportReportSha256"
	case "manifest/profiles/[]/policy", "evidence/policy":
		allowed = "dataPolicyVersion retentionPolicy maskingPolicyVersion evidenceRetention deletionPolicyVersion"
	case "manifest/policyBindings":
		return true
	case "evidence/termsSnapshot":
		allowed = "snapshotID sha256"
	case "evidence/buildBindings":
		allowed = "producerArtifactSha256 readerArtifactSha256 computeArtifactSha256"
	case "terms":
		allowed = "schemaVersion snapshotID scope instruments"
	case "terms/scope":
		allowed = "venue productFamily positionMode"
	case "terms/instruments/[]":
		allowed = "instrumentId venueSymbol settlementAsset quantityStep priceTick contractMultiplier settlementPrecision instrumentTermsVersion"
	default:
		return false
	}
	for _, key := range strings.Fields(allowed) {
		if name == key {
			return true
		}
	}
	return false
}
