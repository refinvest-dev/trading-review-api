package storage

import (
	"context"
	"io"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type RawCandidate struct {
	ObjectKey  string
	SessionID  importing.ID
	ArtifactID int64
	Content    importing.ArtifactContent
}

type RawArtifactStorage interface {
	// Reserve records the candidate under its publication lock before creating
	// the staging file. A key returned with an error identifies committed work.
	Reserve(ctx context.Context, session importing.ID, role string, record func(context.Context, string) error) (string, error)
	Prepare(context.Context, RawCandidate, io.Reader) (importing.RawObject, error)
	RawCandidateFiles
}

type RawCandidateFiles interface {
	Discard(context.Context, string) error
}
