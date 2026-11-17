package transactions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/record"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/unit"
)

func TestCapabilityOnlyWorkflow(t *testing.T) {
	db := testdb.Open(t)
	u := unit.New(db.Pool)
	cause := errors.New("workflow rejected")

	for _, reject := range []bool{false, true} {
		key := "bound-success"
		if reject {
			key = "bound-failure"
		}

		err := u.Run(context.Background(), func(ctx context.Context, records record.Capability, analyses analysis.Capability) error {
			fresh, err := records.Start(ctx, key)
			if err != nil || !fresh {
				return err
			}

			if err := analyses.Complete(ctx, key); err != nil {
				return err
			}

			if reject {
				return cause
			}

			return nil
		})
		if reject {
			if !errors.Is(err, cause) {
				t.Fatal("workflow rejection was lost")
			}

			counts(t, db.Pool, key, 0)
		} else {
			if err != nil {
				t.Fatal(err)
			}

			counts(t, db.Pool, key, 1)
		}
	}
}
