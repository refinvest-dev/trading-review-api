package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/internal/port"
)

type Store struct {
	pool  *pgxpool.Pool
	scope *txscope.Scope
}

func New(pool *pgxpool.Pool, scope *txscope.Scope) *Store { return &Store{pool: pool, scope: scope} }

func (s *Store) Lock(ctx context.Context, t c.Target) (port.Fence, error) {
	var f port.Fence
	err := s.scope.Scan(
		ctx,
		s.pool,
		"SELECT owner,blocked FROM mb_accounts WHERE id=$1 FOR UPDATE",
		[]any{t.Account},
		&f.Owner,
		&f.AccountBlocked,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.ErrDenied
	}

	if err != nil {
		return f, err
	}

	err = s.scope.Scan(
		ctx,
		s.pool,
		"SELECT generation,blocked FROM mb_books WHERE id=$1 AND account=$2 FOR UPDATE",
		[]any{t.Book, t.Account},
		&f.Generation,
		&f.BookBlocked,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		err = c.ErrDenied
	}

	return f, err
}

func (s *Store) HasRevision(ctx context.Context, t c.Target, id string) (bool, error) {
	var ok bool
	err := s.scope.Scan(ctx, s.pool, "SELECT EXISTS(SELECT 1 FROM mb_revisions WHERE id=$1 AND book=$2)", []any{id, t.Book}, &ok)
	return ok, err
}

func (s *Store) write(ctx context.Context, query string, args ...any) error {
	n, err := s.scope.Exec(ctx, s.pool, query, args...)
	if err != nil {
		return err
	}

	if n != 1 {
		return fmt.Errorf("expected one record fixture row, got %d", n)
	}

	return nil
}

func (s *Store) InsertRevision(ctx context.Context, t c.Target, id string) error {
	return s.write(ctx, "INSERT INTO mb_revisions(id,book) VALUES($1,$2)", id, t.Book)
}

func (s *Store) BlockAndSnapshot(ctx context.Context, t c.Target, request string) error {
	if err := s.write(ctx, "UPDATE mb_books SET blocked=true,generation=generation+1 WHERE id=$1", t.Book); err != nil {
		return err
	}

	if err := s.write(
		ctx,
		`INSERT INTO mb_deletions(id,book,generation,record_count)
SELECT $1,$2,b.generation,(SELECT count(*) FROM mb_revisions WHERE book=$2) FROM mb_books b WHERE id=$2`,
		request,
		t.Book,
	); err != nil {
		return err
	}

	_, err := s.scope.Exec(
		ctx,
		s.pool,
		`INSERT INTO mb_record_targets(request_id,id) SELECT $1,id FROM mb_revisions WHERE book=$2`,
		request,
		t.Book,
	)
	return err
}

func (s *Store) HasDeletion(ctx context.Context, t c.Target, request string, generation int64) (bool, error) {
	var ok bool
	err := s.scope.Scan(
		ctx,
		s.pool,
		"SELECT EXISTS(SELECT 1 FROM mb_deletions WHERE id=$1 AND book=$2 AND generation=$3)",
		[]any{request, t.Book, generation},
		&ok,
	)
	return ok, err
}

func (s *Store) Seal(ctx context.Context, t c.Target, request string, count int64) error {
	return s.write(ctx, "UPDATE mb_deletions SET analysis_count=$3 WHERE id=$1 AND book=$2", request, t.Book, count)
}

func (s *Store) DeleteRaw(ctx context.Context, t c.Target) error {
	return s.write(ctx, "UPDATE mb_books SET raw_deleted=true,raw_generation=raw_generation+1 WHERE id=$1", t.Book)
}
