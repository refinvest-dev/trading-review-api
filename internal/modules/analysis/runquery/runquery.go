// Package runquery assembles the two Run queries of ADR-102. It borrows the pool and Runner of its
// caller (ADR-0008) and installs no route.
package runquery

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery/internal/port"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Options struct {
	Pool *pgxpool.Pool
	// Snapshot runs REPEATABLE READ transactions. A Runner of another isolation makes every query
	// unavailable.
	Snapshot *database.Runner
	// BindAccess is the Record capability that reads the current access in the query transaction.
	BindAccess func(*database.Scope) record.Access
}

type Queries struct {
	Get  contract.Get
	List contract.List
}

func New(o Options) (Queries, error) {
	if o.Pool == nil || o.Snapshot == nil || o.BindAccess == nil {
		return Queries{}, contract.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Reader, record.Access) error) error {
		return txError(o.Snapshot.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), o.BindAccess(scope))
		}))
	}
	service := application.New(withTx)

	return Queries{Get: service.Get, List: service.List}, nil
}

// txError keeps what the caller can act on. A read has no unknown outcome.
func txError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, database.ErrCommitUnknown), errors.Is(err, database.ErrRollbackCleanup):
		return contract.ErrUnavailable
	}

	for _, kind := range []error{
		context.Canceled, context.DeadlineExceeded,
		contract.ErrNotFound, contract.ErrDeleted, contract.ErrIntegrity,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return contract.ErrUnavailable
}
