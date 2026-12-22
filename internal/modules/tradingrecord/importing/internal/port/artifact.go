package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

type ImportArtifactStore interface {
	LockArtifactSession(context.Context, ident.OwnerID, ident.BookID, ident.SessionID) (ArtifactSession, error)
	ClaimArtifactKey(context.Context, ident.OwnerID, string, string) (ArtifactClaim, error)
	ArtifactByID(context.Context, ident.SessionID, int64) (*importsession.ArtifactView, error)
	ArtifactByRole(context.Context, ident.SessionID, string) (*importsession.ArtifactView, error)
	InsertArtifact(context.Context, ArtifactSession, NewImportArtifact) error
	CompleteArtifactKey(context.Context, ident.OwnerID, string, int64) error
}

type ArtifactSession struct {
	Owner               ident.OwnerID
	ID                  ident.SessionID
	BookID              ident.BookID
	Status              importing.Status
	Generation, Version int64
}

type ArtifactClaim struct {
	New         bool
	ArtifactID  int64
	Fingerprint string
}

type NewImportArtifact struct {
	ID      int64
	Content rawartifact.Content
	Object  rawartifact.Object
}
