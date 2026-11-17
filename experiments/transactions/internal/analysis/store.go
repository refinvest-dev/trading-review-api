// Package analysis is a tiny fixture module, not the Analysis implementation.
package analysis

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Complete(ctx context.Context, scope *txscope.Scope, key string) error {
	if _, err := scope.Exec(ctx, s.pool, "INSERT INTO analyses(key, txid) VALUES ($1, txid_current())", key); err != nil {
		return err
	}

	_, err := scope.Exec(ctx, s.pool, "INSERT INTO ack_outbox(key) VALUES ($1)", key)
	return err
}

type Capability interface {
	Complete(context.Context, string) error
}

type bound struct {
	store *Store
	scope *txscope.Scope
}

func (s *Store) Bind(scope *txscope.Scope) Capability { return &bound{store: s, scope: scope} }

func (b *bound) Complete(ctx context.Context, key string) error {
	return b.store.Complete(ctx, b.scope, key)
}
