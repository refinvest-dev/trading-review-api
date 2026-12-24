package bootstrap

import (
	"context"
	"crypto/x509"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission"
	recordadmission "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/analysisadmission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// AnalysisSubmissionSettings are explicit values. The analysis Worker mode takes them from its settings.
type AnalysisSubmissionSettings struct {
	ComputeOrigin  string
	ComputeRootCAs *x509.CertPool
	Credential     func(context.Context) (string, error)
	// These take the feature's defaults when zero.
	RequestTimeout  time.Duration
	PrepareLease    time.Duration
	SubmitLease     time.Duration
	MaxPayloadBytes int64
}

// NewAnalysisSubmission composes both stages over a composed preparation and grant issuance. Main reaches it
// only through the analysis Worker mode.
func NewAnalysisSubmission(
	pool *pgxpool.Pool,
	runner *database.Runner,
	prepared *preparation.Preparation,
	grants *preparation.Grants,
	settings AnalysisSubmissionSettings,
) (*submission.Submission, error) {
	if pool == nil || runner == nil || prepared == nil || grants == nil {
		return nil, contract.ErrInvalidArgument
	}

	return submission.New(submission.Options{
		Pool:   pool,
		Runner: runner,
		BindSource: func(scope *database.Scope) record.LockSource {
			return recordadmission.Bind(pool, scope)
		},
		Prepare:         prepared.Prepare,
		Restore:         prepared.Restore,
		Issue:           grants.Issue,
		ComputeOrigin:   settings.ComputeOrigin,
		ComputeRootCAs:  settings.ComputeRootCAs,
		Credential:      settings.Credential,
		RequestTimeout:  settings.RequestTimeout,
		PrepareLease:    settings.PrepareLease,
		SubmitLease:     settings.SubmitLease,
		MaxPayloadBytes: settings.MaxPayloadBytes,
	})
}
