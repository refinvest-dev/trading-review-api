// Package importcreate defines an in-process command, not a public HTTP/auth profile.
package importcreate

import "errors"

// PinProfile is supplied by trusted composition, not an HTTP caller or user body.
// ResolvePins must approve registration, exact hashes/digests and support in one bounded snapshot.
type PinProfile struct {
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
	VersionSetJSON        string
	Origin                PinOrigin
	ManifestJSON          string
	ApprovalEvidenceJSON  string
	TermsSnapshotJSON     string
}

// PinOrigin is composition input, not an HTTP DTO or approval assertion.
type PinOrigin struct {
	HashRule       string
	ManifestSHA256 string
	ProfileID      string
	EvidenceSHA256 string
	TermsID        string
	TermsSHA256    string
}

type Command struct {
	// OwnerID must come from a verified caller; its numeric value is not authority.
	OwnerID                string
	BookID                 string
	Key                    string
	SourceTimezone         string
	ReviewTimezone         string
	DeclaredPositionMode   string
	DataPolicyVersion      *string
	ClientRequestReference *string
}

type Result struct {
	SessionID string
}

var (
	ErrInvalidArgument       = errors.New("invalid import creation input")
	ErrInvalidSourceTimezone = errors.New("invalid import source timezone")
	ErrInvalidReviewTimezone = errors.New("invalid import review timezone")
	ErrVersionUnavailable    = errors.New("import creation policy unavailable")
	ErrNotFound              = errors.New("import creation scope not found")
	ErrDeleted               = errors.New("import creation scope unavailable")
	ErrConflict              = errors.New("import creation key payload conflict")
	ErrIntegrity             = errors.New("import creation state inconsistent")
	ErrUnavailable           = errors.New("import creation unavailable")
	ErrAuthorityDenied       = errors.New("import creation member access denied")
	ErrAuthorityUnavailable  = errors.New("import creation member authority unavailable")
	ErrOutcomeUnknown        = errors.New("import creation commit outcome unknown")
)
