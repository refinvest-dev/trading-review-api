package bootstrap

import (
	"context"
	"crypto/x509"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

// AnalysisPublicationSettings are explicit values. The analysis Worker mode takes them from its settings.
type AnalysisPublicationSettings struct {
	// WorkspaceRoot is the lock and deletion marker root that Book deletion uses. A downloaded payload stays there,
	// encrypted, until it is stored.
	WorkspaceRoot string
	// SnowflakeNode is the provisioned node that allocates result IDs.
	SnowflakeNode    int64
	SnowflakeTimeout time.Duration

	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	// These take the feature's defaults when zero.
	RequestTimeout  time.Duration
	TransferTimeout time.Duration
	Lease           time.Duration
}

// NewAnalysisPublication composes receiving, publishing and acknowledging results. Main reaches it only through the
// analysis Worker mode.
func NewAnalysisPublication(
	pool *pgxpool.Pool, runner *database.Runner, settings AnalysisPublicationSettings,
) (*publication.Publication, func(), error) {
	if pool == nil || runner == nil {
		return nil, nil, contract.ErrInvalidArgument
	}

	module, err := tradingrecord.New(pool)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	revisions, err := module.NewAnalyticsRevisionReader(runner)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}
	ids, err := identity.NewSnowflake(pool, runner, settings.SnowflakeNode, settings.SnowflakeTimeout)
	if err != nil {
		return nil, nil, contract.ErrInvalidArgument
	}
	spools, releaseSpools, err := tradingrecord.OpenRevisionSpools(settings.WorkspaceRoot)
	if err != nil {
		return nil, nil, contract.ErrUnavailable
	}

	capability, err := publication.New(publication.Options{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		BindLatest: func(scope *database.Scope) record.LatestAnalysis {
			return recordadmission.BindLatest(pool, scope)
		},
		Revisions:       revisions,
		Spools:          spools,
		NewResultID:     ids.Next,
		ComputeOrigin:   settings.ComputeOrigin,
		ComputeRootCAs:  settings.ComputeRootCAs,
		Credential:      settings.Credential,
		RequestTimeout:  settings.RequestTimeout,
		TransferTimeout: settings.TransferTimeout,
		Lease:           settings.Lease,
	})
	if err != nil {
		releaseSpools()
		return nil, nil, err
	}

	return capability, func() {
		capability.Close()
		releaseSpools()
	}, nil
}
