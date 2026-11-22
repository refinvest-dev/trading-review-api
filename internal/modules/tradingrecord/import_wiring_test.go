package tradingrecord

import (
	"context"
	"errors"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestImportCreationMissControlPreservesFailurePriority(t *testing.T) {
	miss := persistence.ErrNoCreationReceipt
	for _, test := range []struct {
		name string
		err  error
		want error
	}{
		{"clean-miss", miss, miss},
		{"cleanup", errors.Join(miss, database.ErrRollbackCleanup), command.ErrUnavailable},
		{"unknown", errors.Join(miss, database.ErrCommitUnknown), command.ErrOutcomeUnknown},
		{"safe-unknown", errors.Join(miss, command.ErrOutcomeUnknown, command.ErrUnavailable), command.ErrOutcomeUnknown},
		{"cancelled", errors.Join(miss, context.Canceled), context.Canceled},
		{"deadline", errors.Join(miss, context.DeadlineExceeded), context.DeadlineExceeded},
		{"other-cause", errors.Join(miss, errors.New("private diagnostic")), command.ErrUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := importCreationTxError(context.Background(), test.err); got != test.want {
				t.Fatalf("miss erased failure classification: %v", got)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := importCreationTxError(ctx, miss); got != context.Canceled {
		t.Fatal("clean miss extended cancelled request")
	}
	if got := importCreationError(miss); got != command.ErrUnavailable {
		t.Fatal("internal control leaked at public boundary")
	}
}

func TestPreparationUnknownDoesNotDescribeImportCommit(t *testing.T) {
	for _, err := range []error{database.ErrCommitUnknown, command.ErrOutcomeUnknown, database.ErrRollbackCleanup} {
		if got := importPreparationError(err); got != command.ErrUnavailable {
			t.Fatalf("provider/ID uncertainty became admission uncertainty: %v", got)
		}
	}
}
