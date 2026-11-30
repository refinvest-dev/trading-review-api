package tradingrecord

import (
	"context"
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewBookCreateHTTP prepares the ADR-090 internal POST. The owner drains requests
// before close. The database pool and Runner remain borrowed.
func (m *Module) NewBookCreateHTTP(
	runner *database.Runner,
	options OwnerQueryAdmissionOptions,
	nextID func(context.Context) (int64, error),
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewBookCreateHTTP(m.pool, runner, ownerAdmissionOptions(options, nil, nil), nextID)
}
