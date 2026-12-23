// Package testsupport opens the staged result, its value rules and the payload reader of the Normalization
// Worker to integration tests that share a fixture with other features. Only tests import it.
package testsupport

import (
	"io"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/adapter/postgres"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
)

type StagedItem = domain.StagedItem

var (
	NewStagedItem = domain.NewStagedItem
	Normalize     = domain.Normalize
	ResultCode    = domain.ResultCode
	StageManifest = domain.StageManifest
	StageValue    = domain.StageValue
)

func NewResults(pool *pgxpool.Pool) *postgres.Results { return postgres.NewResults(pool) }

func ReadResult(
	payload io.Reader, pin normalizationrun.ResultPin, accept func(section string, value any) error,
) (map[string]any, error) {
	return compute.ReadResult(payload, pin, accept)
}
