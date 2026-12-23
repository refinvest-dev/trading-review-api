package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/ownerhttp"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAnalysisHTTP prepares the standalone handler of the three ADR-102 operations. Main does not call
// it: the operations stay closed to users until the result reads are adopted, and admission until the
// deletions purge Analysis Runs.
//
// runner is the READ COMMITTED Runner of admission and snapshot a REPEATABLE READ one for the queries.
// The pool and both Runners are borrowed. The caller drains requests before close.
func NewAnalysisHTTP(
	pool *pgxpool.Pool,
	runner, snapshot *database.Runner,
	options tradingrecord.OwnerQueryAdmissionOptions,
	settings config.AnalysisAdmission,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	admit, err := NewAnalysisAdmission(pool, runner, settings, nextID)
	if err != nil {
		return nil, nil, err
	}
	queries, err := runquery.New(runquery.Options{
		Pool:     pool,
		Snapshot: snapshot,
		BindAccess: func(scope *database.Scope) record.Access {
			return recordaccess.Bind(pool, scope)
		},
	})
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}

	access, closeAccess, err := tradingrecord.NewAnalysisAccess(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := ownerhttp.New(ownerhttp.Options{
		Timeout: options.RequestTimeout,
		Access:  access,
		Admit:   admit,
		Get:     queries.Get,
		List:    queries.List,
	})
	if err != nil {
		closeAccess()
		return nil, nil, err
	}

	return handler, closeAccess, nil
}
