package bootstrap

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"net/http"
)

// NewAuthenticatedOwnerQueries prepares the two reads; Main/HTTP mounting and secret provisioning are separate.
// Pool/Runner are borrowed. The owner drains/joins calls before close and pool shutdown.
func NewAuthenticatedOwnerQueries(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (owneradmission.Queries, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryAdmission(options, queries.Account, queries.Book)
}

// NewOwnerQueryHTTP borrows pool/Runner and owns the prepared authority client's cleanup.
// The caller drains/joins HTTP requests before close; Main and TLS listener activation are separate.
func NewOwnerQueryHTTP(pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions) (http.Handler, func(), error) {
	queries, err := NewOwnerQueries(pool, runner)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return tradingrecord.NewOwnerQueryHTTP(options, queries.Account, queries.Book)
}
