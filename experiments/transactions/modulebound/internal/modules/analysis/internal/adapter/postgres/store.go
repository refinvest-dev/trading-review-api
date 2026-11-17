package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *txscope.Scope
}

func New(pool *pgxpool.Pool, scope *txscope.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) one(ctx context.Context, query string, args ...any) error {
	n, err := s.scope.Exec(ctx, s.pool, query, args...)
	if err != nil {
		return err
	}

	if n != 1 {
		return fmt.Errorf("expected one analysis fixture row, got %d", n)
	}

	return nil
}

func (s *Store) Publish(ctx context.Context, t c.Target, id, revision string) error {
	return s.one(ctx, "INSERT INTO mb_analyses(id,book,revision) VALUES($1,$2,$3)", id, t.Book, revision)
}

func (s *Store) Snapshot(ctx context.Context, t c.Target, request string) (int64, error) {
	var count int64
	err := s.scope.Scan(ctx, s.pool, `INSERT INTO mb_analysis_deletions(request_id,book,original_count)
SELECT $1,$2,count(*) FROM mb_analyses WHERE book=$2 RETURNING original_count`, []any{request, t.Book}, &count)
	if err != nil {
		return 0, err
	}

	_, err = s.scope.Exec(
		ctx,
		s.pool,
		"INSERT INTO mb_analysis_targets(request_id,id) SELECT $1,id FROM mb_analyses WHERE book=$2",
		request,
		t.Book,
	)
	return count, err
}

func (s *Store) Purge(ctx context.Context, t c.Target, request string) error {
	// Verify the module-owned plan before deleting; a Record guard alone is insufficient.
	if err := s.one(ctx, "UPDATE mb_analysis_deletions SET purged=true WHERE request_id=$1 AND book=$2", request, t.Book); err != nil {
		return err
	}

	_, err := s.scope.Exec(
		ctx,
		s.pool,
		`DELETE FROM mb_analyses a USING mb_analysis_targets t WHERE t.request_id=$1 AND a.id=t.id AND a.book=$2`,
		request,
		t.Book,
	)
	return err
}
