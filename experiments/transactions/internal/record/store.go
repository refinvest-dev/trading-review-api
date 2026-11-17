// Package record is a tiny fixture module, not the TradingRecord implementation.
package record

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Start reserves idempotency and writes record state inside the supplied Tx.
func (s *Store) Start(ctx context.Context, scope *txscope.Scope, key string) (bool, error) {
	n, err := scope.Exec(ctx, s.pool, "INSERT INTO operations(key) VALUES ($1) ON CONFLICT DO NOTHING", key)
	if err != nil || n == 0 {
		return false, err
	}

	_, err = scope.Exec(ctx, s.pool, "INSERT INTO records(key, txid) VALUES ($1, txid_current())", key)
	return err == nil, err
}

// Capability is the consumer-visible surface of candidate B: no scope argument.
type Capability interface {
	Start(context.Context, string) (bool, error)
}

type bound struct {
	store *Store
	scope *txscope.Scope
}

func (s *Store) Bind(scope *txscope.Scope) Capability { return &bound{store: s, scope: scope} }

func (b *bound) Start(ctx context.Context, key string) (bool, error) {
	return b.store.Start(ctx, b.scope, key)
}
