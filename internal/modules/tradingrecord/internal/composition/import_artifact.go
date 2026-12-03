package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func NewImportArtifactRegistrar(pool *pgxpool.Pool, runner *database.Runner) (importartifact.Register, error) {
	if pool == nil || runner == nil {
		return nil, importartifact.ErrUnavailable
	}

	run := func(ctx context.Context, fn func(context.Context, persistence.ImportArtifactStore) error) error {
		var decisionErr error
		err := runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			decisionErr = fn(ctx, store.New(pool, scope))
			return decisionErr
		})
		switch {
		case err == nil:
			return nil
		case errors.Is(err, database.ErrCommitUnknown):
			return importartifact.ErrOutcomeUnknown
		case errors.Is(err, database.ErrRollbackCleanup):
			return importartifact.ErrUnavailable
		case decisionErr != nil:
			return decisionErr
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			return importartifact.ErrUnavailable
		}
	}
	return func(ctx context.Context, cmd importartifact.Command) (importartifact.Result, error) {
		return service.RegisterArtifact(ctx, run, cmd)
	}, nil
}
