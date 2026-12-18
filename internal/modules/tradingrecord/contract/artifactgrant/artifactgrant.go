// Package artifactgrant defines the single-read access Compute uses to fetch one raw artifact of a
// Normalization dispatch.
package artifactgrant

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrInvalidArgument = errors.New("invalid artifact grant input")
	// ErrNotIssuable means the dispatch, Session, parents or attempt no longer allow a new grant.
	ErrNotIssuable = errors.New("artifact grant is not issuable")
	// ErrIdentityConflict means the pinned descriptor differs from the stored artifact.
	ErrIdentityConflict = errors.New("artifact identity conflicts with the pinned input")
	ErrSourceExpired    = errors.New("source artifact expired")
	// ErrSourceMissing means an artifact that has not expired has no stored object. It is an operational
	// failure and must not be recorded as expiry.
	ErrSourceMissing = errors.New("source artifact object is missing")
	// ErrNotFound is the single answer for every refused redemption.
	ErrNotFound    = errors.New("artifact grant not found")
	ErrUnavailable = errors.New("artifact grant is unavailable")
)

// RedemptionPath is the route prefix Compute calls. One token follows it as a single path segment.
const RedemptionPath = "/internal/trading-review/artifact-grants/"

// Artifact is the input descriptor pinned on the Run.
type Artifact struct {
	ID          int64
	Role        string
	SHA256      string
	ByteSize    int64
	ContentType string
}

type IssueCommand struct {
	DispatchID         string
	SessionID          int64
	AttemptToken       string
	DeletionGeneration int64
	Artifact           Artifact
}

// Grant carries a secret access URI. Callers must not log or persist it.
type Grant struct {
	Artifact  Artifact
	AccessURI string
	ExpiresAt time.Time
}

// Download is the verified plaintext of one consumed grant. The caller closes Body.
type Download struct {
	Body        io.ReadCloser
	ByteSize    int64
	ContentType string
}

type Issue func(context.Context, IssueCommand) (Grant, error)

type Redeem func(context.Context, string) (Download, error)
