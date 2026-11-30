package tradingrecord

import (
	"context"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAccountCreateHTTP prepares only the ADR-089 internal POST. The owner stops
// and joins requests before close. The database pool and Runner are borrowed.
func (m *Module) NewAccountCreateHTTP(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewAccountCreateHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil), nextID)
}
