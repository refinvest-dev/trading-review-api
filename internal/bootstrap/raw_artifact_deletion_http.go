package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewRawArtifactDeletionHTTP prepares the standalone handler. Auth supplies the
// Raw-only DELETE Member lock function on the same primary as the admission Tx.
func NewRawArtifactDeletionHTTP(
	pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	execute, err := newRawArtifactDeletionExecute(pool, runner, nextID)
	if err != nil {
		return nil, nil, err
	}

	return tradingrecord.NewRawArtifactDeletionHTTP(options, execute)
}

func newRawArtifactDeletionExecute(
	pool *pgxpool.Pool, runner *database.Runner, nextID func(context.Context) (int64, error),
) (artifactdelete.ExecuteAuthorized, error) {
	if pool == nil || runner == nil || nextID == nil {
		return nil, owneradmission.ErrConfig
	}
	execute, err := recorddeletion.NewRawArtifactAuthorized(pool, runner, nextID)
	if err != nil {
		return nil, owneradmission.ErrConfig
	}

	return execute, nil
}
