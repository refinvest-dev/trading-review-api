// Package importcreate defines an in-process command, not a public HTTP/auth profile.
package importcreate

import "errors"

// PinProfile is trusted composition input, not a public HTTP request or approval proof.
// Its registration, exact hashes/digests and support must be approved in one snapshot.
type PinProfile struct {
	DataPolicyVersion     string
	RetentionPolicy       string
	MaskingPolicyVersion  string
	EvidenceRetention     string
	DeletionPolicyVersion string
	VersionSetJSON        string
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
	ErrOutcomeUnknown        = errors.New("import creation commit outcome unknown")
)
