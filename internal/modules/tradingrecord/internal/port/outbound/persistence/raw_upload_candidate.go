package persistence

import (
	"context"
)

type RawUploadCandidate struct {
	ArtifactID int64
	ObjectKey  string
	Session    ArtifactSession
}

type RawUploadJournal interface {
	Reserve(context.Context, RawUploadCandidate) error
	ListDue(context.Context, int) ([]string, error)
	// MarkDiscard returns false for an absent or ineligible candidate.
	MarkDiscard(ctx context.Context, key string, onlyDue bool) (bool, error)
	CompleteDiscard(context.Context, string) (bool, error)
}
