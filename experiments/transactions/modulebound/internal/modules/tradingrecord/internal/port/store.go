package port

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

type Fence struct {
	Owner                       string
	AccountBlocked, BookBlocked bool
	Generation                  int64
}

type Store interface {
	Lock(context.Context, c.Target) (Fence, error)
	HasRevision(context.Context, c.Target, string) (bool, error)
	InsertRevision(context.Context, c.Target, string) error
	BlockAndSnapshot(context.Context, c.Target, string) error
	HasDeletion(context.Context, c.Target, string, int64) (bool, error)
	Seal(context.Context, c.Target, string, int64) error
	DeleteRaw(context.Context, c.Target) error
}
