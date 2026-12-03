package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportArtifactRegistrar belongs to trusted composition. The caller supplies
// the current authorized owner and a verified encrypted Object bound to that Session.
func (m *Module) NewImportArtifactRegistrar(runner *database.Runner) (importartifact.Register, error) {
	if m == nil {
		return nil, importartifact.ErrUnavailable
	}

	return composition.NewImportArtifactRegistrar(m.pool, runner)
}
