package bootstrap

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewBookDeletionHTTP prepares the internal handler and authority client. The
// owner drains requests before closing the client. The pool remains borrowed.
func NewBookDeletionHTTP(
	pool *pgxpool.Pool,
	runner *database.Runner,
	options tradingrecord.OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	admit, close, err := NewBookDeletionIngress(pool, runner, options, nextID)
	if err != nil {
		return nil, nil, err
	}
	handler, err := recorddeletion.NewBookHTTP(admit, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}
