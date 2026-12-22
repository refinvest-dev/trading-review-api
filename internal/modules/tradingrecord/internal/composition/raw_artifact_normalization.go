package composition

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	compute "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/compute/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/artifactdeletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func PrepareRawArtifactNormalization(
	pool *pgxpool.Pool, runner *database.Runner, options NormalizationDeletionOptions,
) (artifactdelete.ProcessNormalization, func(), error) {
	execution, err := NewRawArtifactDeletionExecution(pool, runner)
	if err != nil {
		return nil, nil, err
	}
	client, err := compute.New(options)
	if err != nil {
		return nil, nil, artifactdelete.ErrNormalizationConfig
	}

	return artifactdeletion.NewRawNormalizationStep(execution, client.PurgeRawArtifactRun), client.Close, nil
}
