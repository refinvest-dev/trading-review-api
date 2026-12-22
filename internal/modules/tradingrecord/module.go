// Package tradingrecord is the composition entrypoint; business code consumes its small contracts.
package tradingrecord

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

type Module struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Module, error) {
	if pool == nil {
		return nil, ownerquery.ErrUnavailable
	}

	return &Module{pool: pool}, nil
}
