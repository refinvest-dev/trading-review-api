package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
)

type RawArtifactDeletionStore interface {
	Claim(context.Context, artifactdelete.Command, string) (RawArtifactDeletionClaim, error)
	LoadReceipt(context.Context, artifactdelete.Command, int64) (artifactdelete.Receipt, error)
	Resolve(context.Context, artifactdelete.Command) (RawArtifactDeletionTarget, *artifactdelete.Receipt, error)
	StoreNew(context.Context, artifactdelete.Command, RawArtifactDeletionTarget, int64) error
	CompleteKey(context.Context, artifactdelete.Command, int64) error
}

type RawArtifactDeletionClaim struct {
	New         bool
	RequestID   int64
	Fingerprint string
}

// RawArtifactDeletionTarget is obtained under the Account, Book, Session and
// Artifact locks and used only in the transaction that obtained them.
type RawArtifactDeletionTarget struct {
	AccountID       int64
	BookID          int64
	SessionID       int64
	Generation      int64
	SessionVersion  int64
	ArtifactVersion int64
	Role            string
	ObjectKey       *string
	SessionStatus   string
	ActiveRunID     *string
}
