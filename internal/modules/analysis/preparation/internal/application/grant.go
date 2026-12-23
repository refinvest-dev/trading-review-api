package application

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// liveDeletionGeneration is the execution fence of a Run that no deletion blocks (ADR-105 C1). A blocked Run
// has no usable parents, so it is the only generation a grant is issued or redeemed with.
const liveDeletionGeneration int64 = 0

// GrantTokens signs the tokens of the redemption route.
type GrantTokens interface {
	Issue() (hash, accessURI string, err error)
	VerifiedHash(token string) (string, bool)
}

// lockGrantRun locks the Run and its parents for a grant. Anything that no longer allows one, including
// stored parents that do not fit the Run, is inputgrant.ErrNotIssuable.
func lockGrantRun(ctx context.Context, store port.GrantStore, lock record.LockSource, runID int64) (domain.Run, error) {
	run, source, err := lockRun(ctx, store, lock, runID)
	switch {
	case errors.Is(err, errRunGone), errors.Is(err, record.ErrNotFound), errors.Is(err, record.ErrDeleted),
		errors.Is(err, record.ErrIntegrity):
		return domain.Run{}, inputgrant.ErrNotIssuable
	case err != nil:
		return domain.Run{}, err
	}
	if (run.Status != domain.StatusPending && run.Status != domain.StatusRunning) || !pinnedBy(run, source) {
		return domain.Run{}, inputgrant.ErrNotIssuable
	}

	return run, nil
}

// grantUnavailable hides the cause of an infrastructure failure.
func grantUnavailable(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return inputgrant.ErrUnavailable
}
