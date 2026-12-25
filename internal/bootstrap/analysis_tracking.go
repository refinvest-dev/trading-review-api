package bootstrap

import (
	"context"
	"crypto/x509"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// AnalysisTrackingSettings are explicit values. The analysis Worker mode takes them from its settings.
type AnalysisTrackingSettings struct {
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	// These take the feature's defaults when zero.
	RequestTimeout time.Duration
	PollLease      time.Duration
	PollInterval   time.Duration
}

// NewAnalysisTracking composes following confirmed jobs over a composed preparation and grant issuance. Main reaches
// it only through the analysis Worker mode.
func NewAnalysisTracking(
	pool *pgxpool.Pool,
	runner *database.Runner,
	prepared *preparation.Preparation,
	grants *preparation.Grants,
	settings AnalysisTrackingSettings,
) (*tracking.Tracking, error) {
	if pool == nil || runner == nil || prepared == nil || grants == nil {
		return nil, contract.ErrInvalidArgument
	}

	return tracking.New(tracking.Options{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		Issue:          grants.Issue,
		Restore:        prepared.Restore,
		ComputeOrigin:  settings.ComputeOrigin,
		ComputeRootCAs: settings.ComputeRootCAs,
		Credential:     settings.Credential,
		RequestTimeout: settings.RequestTimeout,
		PollLease:      settings.PollLease,
		PollInterval:   settings.PollInterval,
	})
}
