package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewAnalyticsRevisionReader prepares the published V2 Revision read for Analysis. It installs no
// route or Worker.
func (m *Module) NewAnalyticsRevisionReader(runner *database.Runner) (analyticsrevision.Reader, error) {
	if m == nil {
		return nil, analyticsrevision.ErrUnavailable
	}

	return composition.NewAnalyticsRevisionReader(m.pool, runner)
}
