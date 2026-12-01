package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportCreateHTTP prepares the standalone ADR-091 internal POST.
// The owner drains its requests before calling close. Pool and Runner are borrowed.
func (m *Module) NewImportCreateHTTP(
	runner *database.Runner, admission OwnerQueryAdmissionOptions, creation ImportAdmissionOptions,
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	admit, err := m.NewImportAdmission(runner, creation)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewImportCreateHTTP(ownerAdmissionOptions(admission, nil, nil), admit)
}
