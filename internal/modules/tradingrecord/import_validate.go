package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// ImportValidateOptions are startup-validated policy inputs for ValidateImportSession admission.
type ImportValidateOptions = composition.ImportValidateOptions

// NewImportValidator prepares ADR-099 admission for trusted composition. It installs no route and no Worker,
// and the caller supplies the owner and the Member revision already verified from a signed delegation.
func (m *Module) NewImportValidator(runner *database.Runner, options ImportValidateOptions) (importvalidate.Execute, error) {
	if m == nil {
		return nil, importvalidate.ErrUnavailable
	}

	return composition.NewImportValidator(m.pool, runner, options)
}
