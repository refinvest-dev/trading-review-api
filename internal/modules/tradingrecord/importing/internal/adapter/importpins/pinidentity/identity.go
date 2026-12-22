// Package pinidentity checks ADR-085 N/R identity for native metadata binding.
// Identity verification alone does not approve a release or enable admission.
package pinidentity

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Verification contains computed identity values, not support or release approval.
type Verification struct {
	Normalizer     Fingerprint
	Reconstruction Fingerprint
	Composite      Fingerprint
}

// Fingerprint keeps canonical UTF-8 as an immutable string; it is not the stored raw pin.
type Fingerprint struct {
	CanonicalJSON string
	SHA256        string
}

type Failure string

const (
	Specification = "TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1"
	MaxInputBytes = 32768
	MaxTerms      = 128
	MaxDepth      = 3
	MaxScalars    = 200

	ErrJSON               Failure = "json"
	ErrUnicode            Failure = "unicode"
	ErrDuplicateKey       Failure = "duplicate-key"
	ErrShape              Failure = "shape"
	ErrLimit              Failure = "limit"
	ErrNormalizerHash     Failure = "normalizer-hash"
	ErrReconstructionHash Failure = "reconstruction-hash"
	ErrCompositeHash      Failure = "composite-hash"
)

func (failure Failure) Error() string {
	return "import pin identity: " + string(failure)
}

// Verify checks only the new N/R-only identity rule. It does not decode legacy,
// change the input, authorize a profile, or return partially verified output.
func Verify(raw string) (Verification, error) {
	root, err := parse(raw)
	if err != nil {
		return Verification{}, err
	}
	normalizer, reconstruction, err := validate(root)
	if err != nil {
		return Verification{}, err
	}

	normalizerID := fingerprint(withoutHash(normalizer))
	if normalizerID.SHA256 != normalizer["versionSetHash"].text {
		return Verification{}, ErrNormalizerHash
	}

	reconstructionID := fingerprint(withoutHash(reconstruction))
	if reconstructionID.SHA256 != reconstruction["versionSetHash"].text {
		return Verification{}, ErrReconstructionHash
	}

	// Keep the declared, now verified child hashes in the composite projection.
	compositeID := fingerprint(withoutHash(root))
	if compositeID.SHA256 != root["versionSetHash"].text {
		return Verification{}, ErrCompositeHash
	}

	return Verification{
		Normalizer:     normalizerID,
		Reconstruction: reconstructionID,
		Composite:      compositeID,
	}, nil
}

func validate(root object) (object, object, error) {
	if !exactFields(root, "normalizer", "reconstruction", "versionSetHash") {
		return nil, nil, ErrShape
	}
	normalizer := root["normalizer"].members
	reconstruction := root["reconstruction"].members
	if !exactFields(normalizer, "sourceDialectVersionsByArtifactRole", "adapterVersion",
		"normalizerVersion", "canonicalSchemaVersion", "implementationDigest", "versionSetHash") {
		return nil, nil, ErrShape
	}
	if !exactFields(reconstruction, "instrumentTermsVersionByInstrument", "reconstructionPolicyVersion",
		"reconciliationVersion", "reviewUnitSchemaVersion", "evidenceSchemaVersion", "implementationDigest", "versionSetHash") {
		return nil, nil, ErrShape
	}

	roles := normalizer["sourceDialectVersionsByArtifactRole"].members
	if !exactFields(roles, "TRADE_HISTORY", "POSITION_HISTORY") || !validVersions(roles) {
		return nil, nil, ErrShape
	}
	terms := reconstruction["instrumentTermsVersionByInstrument"].members
	if len(terms) == 0 || !validVersions(terms) {
		return nil, nil, ErrShape
	}
	for key := range terms {
		if !validText(key) || utf8.RuneCountInString(key) > MaxScalars {
			return nil, nil, ErrShape
		}
	}

	for _, component := range []object{normalizer, reconstruction} {
		for key, field := range component {
			switch key {
			case "sourceDialectVersionsByArtifactRole", "instrumentTermsVersionByInstrument":
				continue
			case "versionSetHash":
				if !validHash(field) {
					return nil, nil, ErrShape
				}
			case "implementationDigest":
				// Digest text has no version-ID scalar cap; the complete raw input is bounded.
				if field.members != nil || !validText(field.text) {
					return nil, nil, ErrShape
				}
			default:
				if !validVersion(field) {
					return nil, nil, ErrShape
				}
			}
		}
	}
	if !validHash(root["versionSetHash"]) {
		return nil, nil, ErrShape
	}
	return normalizer, reconstruction, nil
}

func exactFields(node object, names ...string) bool {
	if len(node) != len(names) {
		return false
	}
	for _, name := range names {
		if _, present := node[name]; !present {
			return false
		}
	}
	return true
}

func validVersions(node object) bool {
	for _, field := range node {
		if !validVersion(field) {
			return false
		}
	}
	return true
}

func validVersion(field value) bool {
	return field.members == nil && validText(field.text) &&
		utf8.RuneCountInString(field.text) <= MaxScalars &&
		!strings.EqualFold(field.text, "latest") && !strings.EqualFold(field.text, "current")
}

func validText(text string) bool {
	if text == "" || strings.TrimSpace(text) != text {
		return false
	}
	for _, character := range text {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validHash(field value) bool {
	if field.members != nil || len(field.text) != 64 {
		return false
	}
	for _, character := range field.text {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func withoutHash(node object) object {
	projection := make(object, len(node)-1)
	for key, field := range node {
		if key != "versionSetHash" {
			projection[key] = field
		}
	}
	return projection
}

func fingerprint(node object) Fingerprint {
	canonical := appendObject(nil, node)
	hash := sha256.Sum256(canonical)
	return Fingerprint{CanonicalJSON: string(canonical), SHA256: hex.EncodeToString(hash[:])}
}
