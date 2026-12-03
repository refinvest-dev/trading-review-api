package persistence

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type ImportArtifactStore interface {
	LockArtifactSession(context.Context, account.OwnerID, book.ID, importing.ID) (ArtifactSession, error)
	ClaimArtifactKey(context.Context, account.OwnerID, string, string) (ArtifactClaim, error)
	ArtifactByID(context.Context, importing.ID, int64) (*importsession.ArtifactView, error)
	ArtifactByRole(context.Context, importing.ID, string) (*importsession.ArtifactView, error)
	InsertArtifact(context.Context, ArtifactSession, NewImportArtifact) error
	CompleteArtifactKey(context.Context, account.OwnerID, string, int64) error
}

type ArtifactSession struct {
	Owner               account.OwnerID
	ID                  importing.ID
	BookID              book.ID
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
	Content importing.ArtifactContent
	Object  importing.RawObject
}
