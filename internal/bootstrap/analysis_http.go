package bootstrap

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/ownerhttp"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/resultquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recordaccess "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisaccess"
	recordreview "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisreview"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisaccess"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisreview"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAnalysisHTTP prepares the standalone handler of the three ADR-102 operations and of the six result reads
// of ADR-106 to ADR-108, with an authority client of its own. Main serves the same routes behind the gate it
// shares with the other owner operations.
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

	access, closeAccess, err := tradingrecord.NewAnalysisAccess(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := newAnalysisRoutes(pool, snapshot, options.RequestTimeout, admit, access)
	if err != nil {
		closeAccess()
		return nil, nil, err
	}

	return handler, closeAccess, nil
}

// newAnalysisRoutes prepares the eight reads, and the admission of a Run when admit is given.
func newAnalysisRoutes(
	pool *pgxpool.Pool, snapshot *database.Runner, timeout time.Duration, admit admission.Admit, access owneradmission.AnalysisAccess,
) (*ownerhttp.Handler, error) {
	bindAccess := func(scope *database.Scope) record.Access { return recordaccess.Bind(pool, scope) }
	queries, err := runquery.New(runquery.Options{Pool: pool, Snapshot: snapshot, BindAccess: bindAccess})
	if err != nil {
		return nil, owneradmission.ErrConfig
	}
	results, err := resultquery.New(resultquery.Options{
		Pool:       pool,
		Snapshot:   snapshot,
		BindAccess: bindAccess,
		BindReview: func(scope *database.Scope) analysisreview.Reader { return recordreview.Bind(pool, scope) },
	})
	if err != nil {
		return nil, owneradmission.ErrConfig
	}

	return ownerhttp.New(ownerhttp.Options{
		Timeout:   timeout,
		Access:    access,
		Admit:     admit,
		Get:       queries.Get,
		List:      queries.List,
		GetReview: results.Review,
		GetMetric: results.Metric,
		ListUnits: results.Units,
		GetUnit:   results.Unit,
		ListPairs: results.Pairs,

		GetUnitEvidence: results.Evidence,
	})
}
