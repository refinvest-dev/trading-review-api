package persistence

import (
	"context"
	"time"
)

type RawUploadCandidate struct {
	ArtifactID int64
	ObjectKey  string
	Session    ArtifactSession
}

type RawUploadJournal interface {
	Reserve(context.Context, RawUploadCandidate) error
	RawCandidateJournal
}

type DueRawCandidate struct {
	Key       string
	ExpiresAt time.Time
}

type RawCandidateJournal interface {
	ListDue(context.Context, DueRawCandidate, int) ([]DueRawCandidate, error)
	// MarkDiscard returns false for an absent or ineligible candidate.
	MarkDiscard(ctx context.Context, key string, onlyDue bool) (bool, error)
	CompleteDiscard(context.Context, string) (bool, error)
}
