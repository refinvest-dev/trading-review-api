// Package testsupport opens the staged result and the payload reader of the Normalization
// Worker to integration tests that share a fixture with other features. Only tests import it.
package testsupport

import (
	"io"

	"github.com/jackc/pgx/v5/pgxpool"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/postgres"
)

func NewResults(pool *pgxpool.Pool) *postgres.Results { return postgres.NewResults(pool) }

func ReadResult(
	payload io.Reader, pin domain.ResultPin, accept func(section string, value any) error,
) (map[string]any, error) {
	return compute.ReadResult(payload, pin, accept)
}
