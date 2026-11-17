package port

import (
	"context"

	ac "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

// Each consumer receives only the participants needed for its atomic operation.
type PublishTx func(context.Context, func(context.Context, rc.Publication, ac.Publication) error) error

type DeleteTx func(context.Context, func(context.Context, rc.Deletion, ac.Deletion) error) error

type PurgeTx func(context.Context, func(context.Context, ac.Cleanup) error) error

type RawTx func(context.Context, func(context.Context, rc.Raw) error) error
