// Package resultquery assembles the queries of a published analysis result (ADR-106 to ADR-108). It borrows the pool and
// Runner of its caller (ADR-0008) and installs no route.
package resultquery

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type Options struct {
	Pool *pgxpool.Pool
	// Snapshot runs REPEATABLE READ transactions. A Runner of another isolation makes every query
	// unavailable.
	Snapshot *database.Runner
	// BindAccess and BindReview are the Record capabilities of the query transaction.
	BindAccess func(*database.Scope) analysisaccess.Access
	BindReview func(*database.Scope) analysisreview.Reader
}

type Queries struct {
	Review contract.GetReview
	Metric contract.GetMetric
	Units  contract.ListUnits
	Unit   contract.GetUnit
	Pairs  contract.ListPairs
	// Evidence is the one of a unit.
	Evidence contract.GetUnitEvidence
}

func New(o Options) (Queries, error) {
	if o.Pool == nil || o.Snapshot == nil || o.BindAccess == nil || o.BindReview == nil {
		return Queries{}, contract.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Reader, port.Record) error) error {
		return txError(o.Snapshot.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), port.Record{Access: o.BindAccess(scope), Review: o.BindReview(scope)})
		}))
	}
	service := application.New(withTx)

	return Queries{
		Review: service.Review, Metric: service.Metric, Units: service.Units, Unit: service.Unit,
		Pairs: service.Pairs, Evidence: service.Evidence,
	}, nil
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
		contract.ErrNotFound, contract.ErrDeleted, contract.ErrNotReady, contract.ErrFailed, contract.ErrIntegrity,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return contract.ErrUnavailable
}
