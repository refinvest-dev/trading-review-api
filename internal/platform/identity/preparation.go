package identity

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// PreparationError classifies a failed ID allocation as the caller's unavailable error or a cancellation.
// ID preparation precedes the business transaction. Its uncertainty must never
// imply an unknown business commit, and its private causes are not public errors.
func PreparationError(err, unavailable error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrUncertain) || errors.Is(err, database.ErrCommitUnknown) || errors.Is(err, database.ErrRollbackCleanup) {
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
