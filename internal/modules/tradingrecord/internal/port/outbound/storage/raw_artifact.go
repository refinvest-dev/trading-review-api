package storage

import (
	"context"
	"io"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/rawartifact"
)

type RawCandidate struct {
	ObjectKey  string
	SessionID  ident.SessionID
	ArtifactID int64
	Content    rawartifact.Content
}

type RawArtifactStorage interface {
	// Reserve records the candidate under its publication lock before creating
	// the staging file. A key returned with an error identifies committed work.
	Reserve(ctx context.Context, session ident.SessionID, role string, record func(context.Context, string) error) (string, error)
	Prepare(context.Context, RawCandidate, io.Reader) (rawartifact.Object, error)
	RawCandidateFiles
}

type RawCandidateFiles interface {
	Discard(context.Context, string) error
}
