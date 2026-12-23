package application

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

var errRunGone = errors.New("analysis run is gone")

// lockRun holds, parents first, the Account, Book and ImportSession of the Run's Revision and then the Run.
// A missing Run is errRunGone; a refusal of the parents keeps its Record error.
func lockRun(ctx context.Context, store port.RunReader, lock record.LockSource, runID int64) (
	domain.Run, record.Source, error,
) {
	seen, found, err := store.LoadRun(ctx, runID)
	if err != nil {
		return domain.Run{}, record.Source{}, err
	}
	if !found {
		return domain.Run{}, record.Source{}, errRunGone
	}

	source, err := lock(ctx, seen.OwnerID, seen.RevisionID)
	if err != nil {
		return domain.Run{}, record.Source{}, err
	}

	run, found, err := store.LockRun(ctx, runID)
	if err != nil {
		return domain.Run{}, record.Source{}, err
	}
	if !found {
		return domain.Run{}, record.Source{}, errRunGone
	}

	return run, source, nil
}

// pinnedBy reports whether the Revision is still the one the admission of the Run pinned.
func pinnedBy(run domain.Run, source record.Source) bool {
	return source.BookID == run.BookID && source.SessionID == run.SessionID &&
		source.LedgerContentHash == run.LedgerContentHash && source.ManifestHash == run.ManifestHash
}
