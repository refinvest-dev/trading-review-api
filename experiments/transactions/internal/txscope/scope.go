// Package txscope is an experimental transaction boundary, not a production API.
package txscope

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNoTx            = errors.New("transaction required")
	ErrClosed          = errors.New("transaction scope closed")
	ErrNested          = errors.New("nested transaction rejected")
	ErrForeignPool     = errors.New("transaction belongs to another pool")
	ErrCommitUnknown   = errors.New("commit outcome unknown; query durable state")
	ErrRollbackCleanup = errors.New("rollback cleanup failed")
)

type contextKey struct{}

// Scope intentionally exposes a shared technical type for candidate A. This is
// the contract dependency cost being measured; it is not an approved exception.
type Scope struct {
	pool   *pgxpool.Pool
	tx     pgx.Tx
	active atomic.Bool
}

func (s *Scope) check(pool *pgxpool.Pool) error {
	if s == nil {
		return ErrNoTx
	}
	if !s.active.Load() {
		return ErrClosed
	}
	if s.pool != pool {
		return ErrForeignPool
	}
	return nil
}

// Exec is adapter-only. Scope and its Tx must not be used concurrently.
func (s *Scope) Exec(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) (int64, error) {
	if err := s.check(pool); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	tag, err := s.tx.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

// Scan is an adapter-only single-row query helper for the experiment.
func (s *Scope) Scan(ctx context.Context, pool *pgxpool.Pool, query string, args []any, destinations ...any) error {
	if err := s.check(pool); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.tx.QueryRow(ctx, query, args...).Scan(destinations...)
}

type Runner struct {
	pool           *pgxpool.Pool
	commit         func(context.Context, pgx.Tx) error // private fault seam, exercised in package tests
	observeCleanup func(error)
}

type Option func(*Runner)

// WithCleanupObserver observes cleanup failure even during panic unwinding.
// The trusted observer must return promptly and must not panic or perform DB I/O.
// This is experimental configuration, not the final production API.
func WithCleanupObserver(observer func(error)) Option {
	return func(r *Runner) { r.observeCleanup = observer }
}

func New(pool *pgxpool.Pool, options ...Option) *Runner {
	r := &Runner{pool: pool, commit: func(ctx context.Context, tx pgx.Tx) error { return tx.Commit(ctx) }}
	for _, option := range options {
		if option != nil {
			option(r)
		}
	}
	return r
}

func (r *Runner) Run(ctx context.Context, fn func(context.Context, *Scope) error) (err error) {
	if previous, ok := ctx.Value(contextKey{}).(*Scope); ok {
		if !previous.active.Load() {
			return ErrClosed
		}
		return ErrNested
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	s := &Scope{pool: r.pool, tx: tx}
	s.active.Store(true)
	defer func() {
		s.active.Store(false)
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Also runs during panic unwinding; the original panic is not swallowed.
		rollbackErr := tx.Rollback(cleanup)
		if rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			cleanupErr := fmt.Errorf("%w: %w", ErrRollbackCleanup, rollbackErr)
			// A transport/background reader can surface EOF after the deadline fires.
			// Preserve the independent cleanup budget cause as well as the driver error.
			if cause := cleanup.Err(); cause != nil {
				cleanupErr = errors.Join(cleanupErr, cause)
			}
			err = errors.Join(err, cleanupErr)
			if r.observeCleanup != nil {
				r.observeCleanup(cleanupErr)
			}
		}
	}()
	if err = fn(context.WithValue(ctx, contextKey{}, s), s); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = r.commit(ctx, tx); err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrTxCommitRollback) ||
			(errors.As(err, &pgErr) && ((len(pgErr.Code) == 5 && pgErr.Code[:2] == "23") || pgErr.Code == "40001" || pgErr.Code == "40P01")) {
			return err // known constraint/transaction rollback; other commit errors stay conservative
		}
		return fmt.Errorf("%w: %w", ErrCommitUnknown, err)
	}
	return nil
}
