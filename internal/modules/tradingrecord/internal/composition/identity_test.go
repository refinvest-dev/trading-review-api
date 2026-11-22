package composition

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

func TestIDPreparationUsesOperationErrorAndKeepsUncertaintyPriority(t *testing.T) {
	unavailable := errors.New("safe operation unavailable")
	private := errors.New("private allocator/driver diagnostic")
	for _, tc := range []struct {
		name        string
		input, want error
	}{
		{"success", nil, nil},
		{"state", identity.ErrState, unavailable},
		{"clock", identity.ErrClock, unavailable},
		{"private", private, unavailable},
		{"cancel", errors.Join(private, context.Canceled), context.Canceled},
		{"deadline", errors.Join(private, context.DeadlineExceeded), context.DeadlineExceeded},
		{"allocator-uncertain", errors.Join(identity.ErrUncertain, context.Canceled), unavailable},
		{"commit-unknown", errors.Join(database.ErrCommitUnknown, context.Canceled), unavailable},
		{"cleanup", errors.Join(database.ErrRollbackCleanup, context.DeadlineExceeded), unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := idPreparationError(tc.input, unavailable); got != tc.want {
				t.Fatal("ID error classification changed", got)
			}
		})
	}
}
