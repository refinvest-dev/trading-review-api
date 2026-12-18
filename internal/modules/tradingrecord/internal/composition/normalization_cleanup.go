package composition

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/normalizationcleanup"
	store "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/storage/workspace"
	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/normalization"
)

// NewNormalizationCleaner binds one cleanup tick over the database and the Run workspace the receiver uses.
func NewNormalizationCleaner(pool *pgxpool.Pool, workspaceRoot string) (normalizationcleanup.Tick, func(), error) {
	if pool == nil {
		return nil, nil, normalizationcleanup.ErrInvalidArgument
	}
	spools, err := workspace.Open(workspaceRoot)
	if err != nil {
		return nil, nil, normalizationcleanup.ErrInvalidArgument
	}
	cleaner, err := service.NewCleaner(store.NewCleanup(pool), spools)
	if err != nil {
		spools.Close()
		return nil, nil, normalizationcleanup.ErrInvalidArgument
	}

	tick := func(ctx context.Context) (bool, error) {
		more, err := cleaner.Execute(ctx)
		if errors.Is(err, service.ErrCleanupUnavailable) {
			err = normalizationcleanup.ErrUnavailable
		}
		return more, err
	}
	return tick, spools.Close, nil
}
