package analysis

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
)

// AnalyticsInputOptions tunes the input preparation. The zero value is valid.
type AnalyticsInputOptions struct {
	// PageSize bounds the Revision rows held at once; zero takes the default.
	PageSize int
}

// NewAnalyticsInputBuilder prepares the input files and identity of an analysis from published Revisions.
// It installs no route, Worker or storage.
func NewAnalyticsInputBuilder(revisions analyticsrevision.Reader, options AnalyticsInputOptions) (
	analyticsinput.Build, error,
) {
	return composition.NewAnalyticsInputBuilder(revisions, options.PageSize)
}
