package normalization

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"time"
)

// Failure codes a Run or its Session ends with.
const (
	TemporaryFailure  = "TEMPORARY_DEPENDENCY_FAILURE"
	SourceExpired     = "SOURCE_ARTIFACT_EXPIRED"
	IdentityConflict  = "ARTIFACT_IDENTITY_CONFLICT"
	PinMismatch       = "RESULT_VERSION_PIN_MISMATCH"
	SchemaUnsupported = "RESULT_SCHEMA_UNSUPPORTED"
	ContractInvalid   = "INTERNAL_REQUEST_CONTRACT_INVALID"
	InternalError     = "INTERNAL_ERROR"
)

// RejectedRawRetention is how long the raw files of a rejected import stay, counted from the rejection.
const RejectedRawRetention = 24 * time.Hour

// AcceptedRawRetention is how long the raw files of an accepted import stay, counted from the publication.
const AcceptedRawRetention = 7 * 24 * time.Hour

// What an acknowledgement tells Compute about its payload.
const (
	Persisted      = "PERSISTED"
	DiscardedStale = "DISCARDED_STALE"
)

// AcknowledgementKey is stable for one payload and disposition, so a repeated delivery is one request.
func AcknowledgementKey(runID, jobID, payloadID, disposition string) string {
	sum := sha256.Sum256([]byte(runID + ":" + jobID + ":" + payloadID + ":" + disposition))
	return hex.EncodeToString(sum[:])
}

type JobFailureKind int

const (
	// JobRetryable allows a new Compute job for the same Run while the retry budget lasts.
	JobRetryable JobFailureKind = iota
	// JobSourceRejected is a judgment about the uploaded files; the Session is REJECTED.
	JobSourceRejected
	// JobOperational ends the Run with the reported code.
	JobOperational
	// JobUnknown is a code this service does not know.
	JobUnknown
)

// ClassifyJobFailure reads the failure code of a FAILED or CANCELLED Compute job.
func ClassifyJobFailure(code string) JobFailureKind {
	switch code {
	case "ARTIFACT_REFERENCE_EXPIRED", "GRANT_REFRESH_DEADLINE_EXCEEDED", TemporaryFailure:
		return JobRetryable
	case "FILE_FORMAT_INVALID", "REQUIRED_COLUMN_MISSING", "UNSUPPORTED_SOURCE_SCHEMA", "UNSUPPORTED_PRODUCT",
		"UNSUPPORTED_POSITION_MODE", "RECORD_CONFLICT":
		return JobSourceRejected
	case SourceExpired, IdentityConflict, SchemaUnsupported, "INPUT_SET_HASH_MISMATCH",
		"INPUT_HASH_SPECIFICATION_UNSUPPORTED", "SOURCE_CONTENT_HASH_MISMATCH", "SOURCE_CONTENT_LENGTH_MISMATCH",
		"ARTIFACT_ACCESS_DENIED", "VERSION_UNAVAILABLE", "VERSION_INCOMPATIBLE", "CANONICAL_SCHEMA_INCOMPATIBLE",
		"INSTRUMENT_TERMS_UNAVAILABLE", "RESULT_PAYLOAD_LIMIT_EXCEEDED", "RESULT_TRANSPORT_HASH_MISMATCH",
		"RESULT_COUNT_MISMATCH", "RESULT_SECTION_HASH_MISMATCH", "RECONCILIATION_MANIFEST_HASH_MISMATCH",
		"RESULT_HASH_MISMATCH", "EVIDENCE_REFERENCE_INVALID", "RESULT_ITEM_CONFLICT",
		"RESULT_PAYLOAD_LENGTH_MISMATCH", "RESULT_CONTENT_ENCODING_UNSUPPORTED", "RESULT_PAYLOAD_PARSE_FAILED":
		return JobOperational
	}
	return JobUnknown
}

// VersionSet is the part of a Run's identity a job status must echo.
type VersionSet struct {
	HashSpecification, Hash string
	target                  any
}

// ReadVersionSet reads it from the stored identity of a verified Run.
func ReadVersionSet(identityJSON string) (VersionSet, error) {
	var identity struct {
		HashSpecification string         `json:"hashSpecificationVersion"`
		Target            map[string]any `json:"targetVersionSet"`
	}
	if json.Unmarshal([]byte(identityJSON), &identity) != nil {
		return VersionSet{}, ErrInvalidValue
	}
	hash, _ := identity.Target["versionSetHash"].(string)
	if identity.HashSpecification == "" || !lowerSHA(hash) {
		return VersionSet{}, ErrInvalidValue
	}
	return VersionSet{HashSpecification: identity.HashSpecification, Hash: hash, target: identity.Target}, nil
}

// Matches compares JSON values, so key order and spacing do not matter.
func (v VersionSet) Matches(hashSpecification string, target json.RawMessage) bool {
	var reported any
	return hashSpecification == v.HashSpecification && json.Unmarshal(target, &reported) == nil &&
		reflect.DeepEqual(reported, v.target)
}
