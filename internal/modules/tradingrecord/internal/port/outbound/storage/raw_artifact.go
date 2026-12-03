package storage

import (
	"context"
	"io"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
)

type RawCandidate struct {
	SessionID  importing.ID
	ArtifactID int64
	Content    importing.ArtifactContent
}

type RawArtifactStorage interface {
	Prepare(context.Context, RawCandidate, io.Reader) (importing.RawObject, error)
	Discard(importing.RawObject) error
}
