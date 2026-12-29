package normalizationrun

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// ResultPin is the immutable result schema/hash pair a Run is admitted with.
type ResultPin struct{ SchemaVersion, HashSpecificationVersion string }

// ResultPinV1 is the only pair a new admission uses.
var ResultPinV1 = ResultPin{
	SchemaVersion:            "TRADING_NORMALIZATION_RESULT_V1",
	HashSpecificationVersion: "TRADING_NORMALIZATION_RESULT_HASH_V1",
}

// ResultPinV2 adds the analytics input supplement (ADR-070).
var ResultPinV2 = ResultPin{
	SchemaVersion:            "TRADING_NORMALIZATION_RESULT_V2",
	HashSpecificationVersion: "TRADING_NORMALIZATION_RESULT_HASH_V2",
}

// AnalyticsInputSupplement is the stored section that only a ResultPinV2 result has. Normalization writes it and
// the Revision read finds it by this name.
const AnalyticsInputSupplement = "ANALYTICS_INPUT_SUPPLEMENT"

// Supported reports whether the pair can be calculated and verified. A crossed pair is not supported. What a
// Worker claims is its own list.
func (p ResultPin) Supported() bool { return p == ResultPinV1 || p == ResultPinV2 }

// LogicalKey binds the owner scope, the input identity, the deletion generation and the result pair.
func LogicalKey(owner int64, inputSetHash string, generation int64, pin ResultPin) (string, error) {
	if owner <= 0 || !lowerSHA(inputSetHash) || generation < 0 || !pin.Supported() {
		return "", ErrInvalidValue
	}
	return hashValue(map[string]any{
		"ownerScope":                     strconv.FormatInt(owner, 10),
		"inputSetHash":                   inputSetHash,
		"deletionGeneration":             generation,
		"resultSchemaVersion":            pin.SchemaVersion,
		"resultHashSpecificationVersion": pin.HashSpecificationVersion,
	})
}

// ComputeKey is the immutable create identity of one Compute job.
func ComputeKey(runID, logicalKey, initialAttemptToken, versionSetHash string, generation int64) (string, error) {
	if !validUUID(runID) || !validUUID(initialAttemptToken) || !lowerSHA(logicalKey) || !lowerSHA(versionSetHash) || generation < 0 {
		return "", ErrInvalidValue
	}
	return hashValue(map[string]any{
		"operationKind":          "NORMALIZATION",
		"coreLogicalAggregateId": runID,
		"logicalRequestKey":      logicalKey,
		"initialAttemptToken":    initialAttemptToken,
		"targetVersionSetHash":   versionSetHash,
		"deletionGeneration":     generation,
	})
}

// ValidateFingerprint is the public idempotency fingerprint: each part is framed by its UTF-8 byte
// length and ':' before hashing. Target is the canonical request target, or empty when none was sent.
func ValidateFingerprint(sessionID int64, canonicalTarget string) string {
	return requestFingerprint(strconv.FormatInt(sessionID, 10), canonicalTarget, "validate")
}

// RetryFingerprint is the public idempotency fingerprint of an explicit retry, which has no target. It keeps the
// parts Core used, so a key that Core admitted is recognized as the same request.
func RetryFingerprint(sessionID int64) string {
	return requestFingerprint(strconv.FormatInt(sessionID, 10), "", "retry")
}

func requestFingerprint(parts ...string) string {
	var framed []byte
	for _, part := range parts {
		framed = strconv.AppendInt(framed, int64(len(part)), 10)
		framed = append(framed, ':')
		framed = append(framed, part...)
	}
	digest := sha256.Sum256(framed)
	return hex.EncodeToString(digest[:])
}

func hashValue(value map[string]any) (string, error) {
	text, err := canonical(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(text)
	return hex.EncodeToString(digest[:]), nil
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
