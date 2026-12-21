package composition

import (
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/application/analyticsinput"
	revision "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
)

// defaultAnalyticsPageSize keeps one page of rows in memory while the input files are written.
const defaultAnalyticsPageSize = 500

// NewAnalyticsInputBuilder takes pageSize zero as the default.
func NewAnalyticsInputBuilder(revisions revision.Reader, pageSize int) (contract.Build, error) {
	if pageSize == 0 {
		pageSize = defaultAnalyticsPageSize
	}
	if revisions == nil || pageSize < 1 || pageSize > revision.MaxPageSize {
		return nil, contract.ErrUnavailable
	}

	return app.NewBuilder(revisions, pageSize).Build, nil
}
