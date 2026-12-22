package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportCreateHTTP prepares the standalone ADR-091 internal POST.
// The owner drains its requests before calling close. Pool and Runner are borrowed.
func (m *Module) NewImportCreateHTTP(
	runner *database.Runner, admission OwnerQueryAdmissionOptions, creation importing.AdmissionOptions,
) (http.Handler, func(), error) {
	if m == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	admit, err := importing.NewAdmission(m.pool, runner, creation)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}
	return composition.NewImportCreateHTTP(ownerAdmissionOptions(admission, nil, nil), admit)
}
