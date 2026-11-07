package port

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
)

type Store interface {
	Publish(context.Context, c.Target, string, string) error
	Snapshot(context.Context, c.Target, string) (int64, error)
	Purge(context.Context, c.Target, string) error
}
