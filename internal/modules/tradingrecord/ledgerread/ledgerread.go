// Package ledgerread assembles the owner-scoped reads of published LedgerRevisions (ADR-103). Callers supply
// the verified owner; it installs no route or authentication profile.
package ledgerread

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// New prepares both reads for a caller that has checked current Member authority.
func New(pool *pgxpool.Pool, runner *database.Runner) (ledgerrevision.Get, ledgerrevision.List, error) {
	if pool == nil || runner == nil {
		return nil, nil, ledgerrevision.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Reader) error) error {
		return readError(runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, postgres.New(pool, scope))
		}))
	}

	return application.NewGet(withTx), application.NewList(withTx), nil
}

// readError keeps the kinds of the contract and hides every database failure.
func readError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, database.ErrRollbackCleanup) {
		return ledgerrevision.ErrUnavailable
	}
	for _, kind := range []error{context.Canceled, context.DeadlineExceeded,
		ledgerrevision.ErrNotFound, ledgerrevision.ErrDeleted, ledgerrevision.ErrIntegrity} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return ledgerrevision.ErrUnavailable
}
