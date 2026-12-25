package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analyticsrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/revisionfiles"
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

// OpenRevisionFileGuard lets Analysis keep its input files under the deletion rules of the Revision's files.
// workspaceRoot is the one Book deletion uses; the returned function releases it.
func OpenRevisionFileGuard(workspaceRoot string) (revisionfiles.Guard, func(), error) {
	return composition.OpenRevisionFileGuard(workspaceRoot)
}

// OpenRevisionSpools lets Analysis keep a downloaded result on disk, under the same rules, until it is stored.
func OpenRevisionSpools(workspaceRoot string) (revisionfiles.CreateSpool, func(), error) {
	return composition.OpenRevisionSpools(workspaceRoot)
}
