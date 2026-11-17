// Package dbretry is an opt-in, DB-only retry experiment, not production policy.
package dbretry

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

var ErrBudget = errors.New("DB retry attempt budget exhausted")

type Within func(context.Context, func(context.Context, *txscope.Scope) error) error

func Retryable(err error) bool {
	if err == nil ||
		errors.Is(err, ErrBudget) ||
		errors.Is(err, txscope.ErrCommitUnknown) ||
		errors.Is(err, txscope.ErrRollbackCleanup) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	var server *pgconn.PgError
	return errors.As(err, &server) && (server.Code == "40001" || server.Code == "40P01")
}

// Run starts a fresh transaction and reruns the complete callback on each attempt.
// The caller owns replay safety: no external I/O or mutable aggregates reused.
// No backoff is selected here; production budgets/jitter are a separate policy.
func Run(
	ctx context.Context,
	maxAttempts int,
	within Within,
	fn func(context.Context, *txscope.Scope) error,
) error {
	if maxAttempts < 1 {
		return ErrBudget
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := within(ctx, fn)
		if err == nil || !Retryable(err) {
			return err
		}

		if canceled := ctx.Err(); canceled != nil {
			return errors.Join(err, canceled)
		}

		if attempt == maxAttempts {
			return errors.Join(ErrBudget, err)
		}
	}

	return ErrBudget
}
