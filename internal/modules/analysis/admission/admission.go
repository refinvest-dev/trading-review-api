// Package admission assembles runTradingAnalysis admission (ADR-102). It borrows the pool and Runner of
// its caller (ADR-0008) and installs no route or Worker.
package admission

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/application"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/port"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Settings is the deployment's approved VersionSet, tzdb version, preparation timeout and trade limit.
type Settings = application.Settings

// ErrSettings is returned for a VersionSet that cannot be registered or for missing values.
var ErrSettings = application.ErrSettings

type Options struct {
	Pool   *pgxpool.Pool
	Runner *database.Runner
	// BindSource is the Record capability that locks the Revision in the admission transaction.
	BindSource func(*database.Scope) record.LockSource
	// BindTrades is the Record capability that counts the trades of that Revision in the same transaction.
	BindTrades func(*database.Scope) record.CountTrades
	// NextRunID issues a Run ID outside a business transaction.
	NextRunID func(context.Context) (int64, error)
	Settings  Settings
}

func New(o Options) (contract.Admit, error) {
	if o.Pool == nil || o.Runner == nil || o.BindSource == nil || o.BindTrades == nil {
		return nil, contract.ErrUnavailable
	}

	withTx := func(ctx context.Context, fn func(context.Context, port.Store, port.Source) error) error {
		return txError(o.Runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			return fn(ctx, store.New(o.Pool, scope), port.Source{Lock: o.BindSource(scope), CountTrades: o.BindTrades(scope)})
		}))
	}

	service, err := application.New(
		application.Dependencies{WithTx: withTx, NextRunID: o.NextRunID, Now: time.Now},
		o.Settings,
	)
	if err != nil {
		return nil, err
	}

	return service.Admit, nil
}

// txError keeps what the caller can act on: the refusals of the contract, a rolled back race and a
// commit that may have happened.
func txError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, database.ErrCommitUnknown):
		return errors.Join(contract.ErrOutcomeUnknown, database.ErrCommitUnknown)
	case errors.Is(err, database.ErrRollbackCleanup):
		return contract.ErrUnavailable
	}

	var server *pgconn.PgError
	if errors.As(err, &server) && (server.Code == "40001" || server.Code == "40P01") {
		return contract.ErrConcurrent
	}
	var limited contract.TooManyTrades
	if errors.As(err, &limited) {
		return limited
	}
	for _, kind := range []error{
		context.Canceled, context.DeadlineExceeded,
		contract.ErrInvalidConfig, contract.ErrVersionUnavailable, contract.ErrInputUnavailable,
		contract.ErrNotFound, contract.ErrDeleted, contract.ErrPayloadConflict, contract.ErrStateConflict,
		contract.ErrAuthorityDenied, contract.ErrAuthorityUnavailable, contract.ErrIntegrity,
	} {
		if errors.Is(err, kind) {
			return kind
		}
	}

	return contract.ErrUnavailable
}
