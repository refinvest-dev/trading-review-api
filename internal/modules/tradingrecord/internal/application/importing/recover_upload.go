package importing

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/storage"
)

type CandidateRecovery struct {
	journal persistence.RawCandidateJournal
	files   storage.RawCandidateFiles
}

func NewCandidateRecovery(journal persistence.RawCandidateJournal, files storage.RawCandidateFiles) CandidateRecovery {
	return CandidateRecovery{journal: journal, files: files}
}

// RecoverCandidates processes one explicitly requested batch.
func (r CandidateRecovery) RecoverCandidates(ctx context.Context, limit int) (int, error) {
	var after persistence.DueRawCandidate
	return r.recoverBatch(ctx, &after, limit)
}

// ScheduledBatches is for one serial Worker loop. It visits later rows even if
// older rows fail repeatedly, then returns to the start. The cursor has no
// effect on the durable disposition and can restart from the start on boot.
func (r CandidateRecovery) ScheduledBatches() importartifact.RecoverCandidates {
	var after persistence.DueRawCandidate
	return func(ctx context.Context, limit int) (int, error) {
		return r.recoverBatch(ctx, &after, limit)
	}
}

func (r CandidateRecovery) recoverBatch(ctx context.Context, after *persistence.DueRawCandidate, limit int) (int, error) {
	if limit <= 0 {
		return 0, importartifact.ErrInvalidArgument
	}
	due, err := r.journal.ListDue(ctx, *after, limit)
	if err != nil {
		return 0, err
	}
	if len(due) == 0 && after.Key != "" {
		*after = persistence.DueRawCandidate{}
		due, err = r.journal.ListDue(ctx, *after, limit)
		if err != nil {
			return 0, err
		}
	}

	completed := 0
	var firstErr error
	for _, candidate := range due {
		if err := ctx.Err(); err != nil {
			return completed, err
		}
		*after = candidate
		done, err := r.discardCandidate(ctx, candidate.Key, true)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if done {
			completed++
		}
	}
	return completed, firstErr
}

func (r CandidateRecovery) discardCandidate(ctx context.Context, key string, onlyDue bool) (bool, error) {
	marked, err := r.journal.MarkDiscard(ctx, key, onlyDue)
	if err != nil || !marked {
		return false, err
	}
	if err := r.files.Discard(ctx, key); err != nil {
		return false, err
	}
	return r.journal.CompleteDiscard(ctx, key)
}
