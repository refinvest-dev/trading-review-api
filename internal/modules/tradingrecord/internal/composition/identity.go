package composition

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// ID preparation precedes the business transaction. Its uncertainty must never
// imply an unknown business commit, and its private causes are not public errors.
func idPreparationError(err, unavailable error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, identity.ErrUncertain) || errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) {
		return unavailable
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return unavailable
}
