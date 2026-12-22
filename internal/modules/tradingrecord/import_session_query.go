package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// MaxImportSessionListResponseBytes is the ceiling supported by the Core relay decoder.
const MaxImportSessionListResponseBytes = 128 << 20

// NewImportSessionListHTTP prepares the list handler with an explicit response
// budget. The caller owns route mounting and request drain.
func (m *Module) NewImportSessionListHTTP(
	runner *database.Runner, options OwnerQueryAdmissionOptions, responseBytes int,
) (http.Handler, func(), error) {
	admission := ownerAdmissionOptions(options, nil, nil)
	if err := m.bindImportSessionList(runner, &admission, responseBytes); err != nil {
		return nil, nil, err
	}
	return composition.NewOwnerHTTP(admission)
}

func (m *Module) bindImportSessionList(runner *database.Runner, admission *composition.OwnerAdmissionOptions, responseBytes int) error {
	if m == nil || responseBytes <= 0 || responseBytes > MaxImportSessionListResponseBytes {
		return owneradmission.ErrConfig
	}
	list, err := importing.NewSessionList(m.pool, runner, admission.Now)
	if err != nil {
		return owneradmission.ErrConfig
	}

	admission.ListImportSessions = list
	admission.ImportSessionListResponseBytes = responseBytes
	return nil
}
