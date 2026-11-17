// Package unit demonstrates a callback whose consumer sees capabilities only.
package unit

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/analysis"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/record"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

type Unit struct {
	runner   *txscope.Runner
	records  *record.Store
	analyses *analysis.Store
}

func New(pool *pgxpool.Pool) *Unit {
	return &Unit{
		runner:   txscope.New(pool),
		records:  record.New(pool),
		analyses: analysis.New(pool),
	}
}

func (u *Unit) Run(
	ctx context.Context,
	fn func(context.Context, record.Capability, analysis.Capability) error,
) error {
	return u.runner.Run(ctx, func(ctx context.Context, s *txscope.Scope) error {
		return fn(ctx, u.records.Bind(s), u.analyses.Bind(s))
	})
}
