// Package analyticsinput builds the two immutable input files of an analysis and their ADR-069 identity
// from one published V2 LedgerRevision. It creates no Run, stores nothing and calls no Compute.
package analyticsinput

import (
	"context"
	"errors"
	"fmt"
	"io"
)

var (
	// ErrInvalidArgument covers the command: an ID, a reference, the AnalysisConfig or the VersionSet.
	ErrInvalidArgument = errors.New("invalid analytics input command")
	// ErrNotFound is a Revision the owner cannot see, including one deleted while it was read.
	ErrNotFound = errors.New("analytics input revision not found")
	// ErrUnsupported is a Revision without the engine inputs of the V2 result pair.
	ErrUnsupported = errors.New("analytics input is unavailable for this revision")
	ErrIntegrity   = errors.New("published revision does not match its hashes and counts")
	// ErrEvidenceReference is an ErrIntegrity in which the manifest, an evidence reference or an instrument
	// term does not resolve, as opposed to a hash or count that differs (ADR-105 C5).
	ErrEvidenceReference = fmt.Errorf("%w: invalid manifest or evidence reference", ErrIntegrity)
	ErrUnavailable       = errors.New("analytics input unavailable")
)

// Command carries verified values. OwnerID is not authentication.
type Command struct {
	OwnerID    string
	RevisionID string
	// The references under which the caller keeps the two files.
	LedgerReferenceID   string
	ManifestReferenceID string
	// AnalysisConfigJSON is an InternalAnalysisConfig; every property is required.
	AnalysisConfigJSON []byte
	// TargetVersionSetJSON is an InternalAnalyticsVersionSet. It is used whole, with its versionSetHash
	// as received.
	TargetVersionSetJSON []byte
}

// Artifact describes the exact bytes written for one file.
type Artifact struct {
	CoreReferenceID string
	MediaType       string
	ByteSize        int64
	SHA256          string
}

type Result struct {
	AnalysisConfigJSON     []byte
	AnalysisConfigHash     string
	InputIdentityJSON      []byte
	AnalysisInputHash      string
	LedgerContentHash      string
	ManifestHash           string
	CapabilitySnapshot     []string
	LedgerRevisionContent  Artifact
	ReconciliationManifest Artifact
}

// Build writes both files while it reads the Revision. Only a nil error makes the written bytes an
// input; after an error the caller discards whatever reached the two writers.
type Build func(ctx context.Context, command Command, ledger, manifest io.Writer) (Result, error)
