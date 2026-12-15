package deletion

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func (c *Client) PurgeRawArtifactRun(ctx context.Context, target artifactdelete.NormalizationTarget) (artifactdelete.NormalizationReceipt, error) {
	reply, err := c.purge(ctx, target.RunID, target.SessionID, target.SourceGeneration, target.RequestID, target.Generation)
	if err != nil {
		return artifactdelete.NormalizationReceipt{}, rawNormalizationError(err)
	}

	return artifactdelete.NormalizationReceipt{
		Target: target, VerifiedAbsentAt: reply.VerifiedAbsentAt, RetryAfter: reply.RetryAfter,
	}, nil
}

func rawNormalizationError(err error) error {
	switch {
	case errors.Is(err, bookdelete.ErrInvalidArgument):
		return artifactdelete.ErrInvalidArgument
	case errors.Is(err, bookdelete.ErrNormalizationConfig):
		return artifactdelete.ErrNormalizationConfig
	case errors.Is(err, bookdelete.ErrNormalizationConflict):
		return artifactdelete.ErrNormalizationConflict
	case errors.Is(err, bookdelete.ErrNormalizationReceipt):
		return artifactdelete.ErrNormalizationProof
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	default:
		return artifactdelete.ErrNormalizationUnavailable
	}
}
