package importing

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
)

// RecoverCandidates processes up to limit expired or explicitly discarded candidates for this storage root.
func (u ArtifactUploader) RecoverCandidates(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, importartifact.ErrInvalidArgument
	}
	keys, err := u.journal.ListDue(ctx, limit)
	if err != nil {
		return 0, err
	}

	completed := 0
	var firstErr error
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return completed, err
		}
		done, err := u.discardCandidate(ctx, key, true)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if done {
			completed++
		}
	}
	return completed, firstErr
}

func (u ArtifactUploader) discardCandidate(ctx context.Context, key string, onlyDue bool) (bool, error) {
	marked, err := u.journal.MarkDiscard(ctx, key, onlyDue)
	if err != nil || !marked {
		return false, err
	}
	if err := u.storage.Discard(ctx, key); err != nil {
		return false, err
	}
	return u.journal.CompleteDiscard(ctx, key)
}
