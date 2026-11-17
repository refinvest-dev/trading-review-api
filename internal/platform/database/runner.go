// Package database owns technical PostgreSQL transaction lifetime, not business guards.
package database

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
	ErrInvalidConfig   = errors.New("invalid database runner configuration")
	ErrNoTx            = errors.New("transaction required")
	ErrClosed          = errors.New("transaction scope closed")
	ErrNested          = errors.New("nested transaction rejected")
	ErrForeignPool     = errors.New("transaction belongs to another pool")
	ErrCommitUnknown   = errors.New("commit outcome unknown; query durable state")
	ErrRollbackCleanup = errors.New("rollback cleanup failed")
)

type contextKey struct{}

// Scope is composition/adapter-only, must not be copied or used concurrently.
// A valid transaction does not establish ownership or business Scope Guard authority.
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

func (s *Scope) Exec(ctx context.Context, pool *pgxpool.Pool, query string, args ...any) (int64, error) {
	if err := s.check(pool); err != nil {
		return 0, err
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	tag, err := s.tx.Exec(ctx, query, args...)
	return tag.RowsAffected(), err
}

func (s *Scope) Scan(
	ctx context.Context,
	pool *pgxpool.Pool,
	query string,
	args []any,
	destinations ...any,
) error {
	if err := s.check(pool); err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return s.tx.QueryRow(ctx, query, args...).Scan(destinations...)
}

type Options struct {
	CleanupTimeout time.Duration
	// ObserveCleanup must return promptly, must not panic or perform DB I/O.
	// Log classified metadata only; driver errors can contain sensitive information.
	ObserveCleanup func(error)
	Isolation      pgx.TxIsoLevel
}

type Runner struct {
	pool    *pgxpool.Pool
	options Options
}

func NewRunner(pool *pgxpool.Pool, options Options) (*Runner, error) {
	if pool == nil || options.CleanupTimeout <= 0 || options.ObserveCleanup == nil {
		return nil, ErrInvalidConfig
	}
	if options.Isolation == "" {
		options.Isolation = pgx.ReadCommitted
	}

	switch options.Isolation {
	case pgx.ReadCommitted, pgx.RepeatableRead, pgx.Serializable:
	default:
		return nil, ErrInvalidConfig
	}

	return &Runner{pool: pool, options: options}, nil
}

func commitFailure(err error) error {
	if err == nil {
		return nil
	}

	var server *pgconn.PgError
	if errors.Is(err, pgx.ErrTxCommitRollback) ||
		(errors.As(err, &server) &&
			((len(server.Code) == 5 &&
				server.Code[:2] == "23") ||
				server.Code == "40001" ||
				server.Code == "40P01")) {
		return err
	}

	return fmt.Errorf("%w: %w", ErrCommitUnknown, err)
}

func (r *Runner) Run(ctx context.Context, fn func(context.Context, *Scope) error) (err error) {
	if r == nil || r.pool == nil || r.options.ObserveCleanup == nil || fn == nil {
		return ErrInvalidConfig
	}

	if previous, ok := ctx.Value(contextKey{}).(*Scope); ok {
		if !previous.active.Load() {
			return ErrClosed
		}

		return ErrNested
	}

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: r.options.Isolation})
	if err != nil {
		return err
	}

	s := &Scope{pool: r.pool, tx: tx}
	s.active.Store(true)
	defer func() {
		s.active.Store(false)
		cleanup, cancel := context.WithTimeout(context.Background(), r.options.CleanupTimeout)
		defer cancel()

		rollbackErr := tx.Rollback(cleanup)
		if rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			cleanupErr := fmt.Errorf("%w: %w", ErrRollbackCleanup, rollbackErr)
			if cause := cleanup.Err(); cause != nil {
				cleanupErr = errors.Join(cleanupErr, cause)
			}

			err = errors.Join(err, cleanupErr)
			// Also runs during panic unwinding, without replacing the original panic.
			r.options.ObserveCleanup(cleanupErr)
		}
	}()

	if err = fn(context.WithValue(ctx, contextKey{}, s), s); err != nil {
		return err
	}

	if err = ctx.Err(); err != nil {
		return err
	}

	return commitFailure(tx.Commit(ctx))
}
