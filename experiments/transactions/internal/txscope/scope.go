// Package txscope is a test-only compatibility facade over the runtime Runner.
// It owns no transaction engine and must not be imported by runtime code.
package txscope

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Scope = database.Scope

type Runner = database.Runner

var (
	ErrNoTx            = database.ErrNoTx
	ErrClosed          = database.ErrClosed
	ErrNested          = database.ErrNested
	ErrForeignPool     = database.ErrForeignPool
	ErrCommitUnknown   = database.ErrCommitUnknown
	ErrRollbackCleanup = database.ErrRollbackCleanup
)

type Option func(*database.Options)

func WithCleanupObserver(observer func(error)) Option {
	return func(o *database.Options) { o.ObserveCleanup = observer }
}

func New(pool *pgxpool.Pool, options ...Option) *Runner {
	config := database.Options{CleanupTimeout: 5 * time.Second, ObserveCleanup: func(error) {}}

	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	runner, err := database.NewRunner(pool, config)
	if err != nil {
		panic(err)
	}

	return runner
}
