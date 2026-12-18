package persistence

import (
	"context"
	"time"
)

// ArtifactGrantBinding names the one dispatch attempt and artifact a grant belongs to.
type ArtifactGrantBinding struct {
	DispatchID         string
	SessionID          int64
	ArtifactID         int64
	AttemptToken       string
	DeletionGeneration int64
}

// ArtifactGrantSource is the stored artifact of a binding whose parents and Run still allow access.
type ArtifactGrantSource struct {
	ObjectKey    string
	Role         string
	SHA256       string
	ByteSize     int64
	ContentType  string
	RawExpiresAt time.Time
}

type ArtifactGrantRecord struct {
	Binding              ArtifactGrantBinding
	Source               ArtifactGrantSource
	TokenHash            string
	CreatedAt, ExpiresAt time.Time
}

type ConsumedArtifactGrant struct {
	ArtifactID  int64
	ObjectKey   string
	KeyVersion  string
	WrappedDEK  []byte
	SHA256      string
	ByteSize    int64
	ContentType string
}

// ArtifactGrantReader reports false when the binding no longer allows access. Expiry is left to the caller.
type ArtifactGrantReader interface {
	LoadGrantSource(context.Context, ArtifactGrantBinding) (ArtifactGrantSource, bool, error)
}

// ArtifactGrantStore records a grant inside one transaction.
type ArtifactGrantStore interface {
	// LockGrantParents shares Account, Book and Session in the deletion admission order.
	LockGrantParents(context.Context, ArtifactGrantBinding) (bool, error)
	// InsertGrant writes the hash only while every condition of the source still holds.
	InsertGrant(context.Context, ArtifactGrantRecord) (bool, error)
}

// ArtifactGrantConsumer marks an unconsumed, unexpired and still allowed grant as used, once.
type ArtifactGrantConsumer interface {
	ConsumeGrant(ctx context.Context, tokenHash string, now time.Time) (ConsumedArtifactGrant, bool, error)
}
