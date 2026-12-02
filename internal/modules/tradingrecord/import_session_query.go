package tradingrecord

import (
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportSessionQuery prepares an in-process read for a caller that has checked current Member authority.
func (m *Module) NewImportSessionQuery(runner *database.Runner, now func() time.Time) (importsession.Get, error) {
	if m == nil {
		return nil, importsession.ErrUnavailable
	}

	return composition.NewImportSessionQuery(m.pool, runner, now)
}

// NewImportSessionList prepares a Book-scoped read for a caller that has checked current Member authority.
func (m *Module) NewImportSessionList(runner *database.Runner, now func() time.Time) (importsession.List, error) {
	if m == nil {
		return nil, importsession.ErrUnavailable
	}

	return composition.NewImportSessionList(m.pool, runner, now)
}

// NewImportSessionListHTTP prepares the list handler with an explicit response
// budget. The caller owns route mounting and request drain.
func (m *Module) NewImportSessionListHTTP(
	runner *database.Runner, options OwnerQueryAdmissionOptions, responseBytes int,
) (http.Handler, func(), error) {
	list, err := m.NewImportSessionList(runner, options.Now)
	if err != nil {
		return nil, nil, owneradmission.ErrConfig
	}

	admission := ownerAdmissionOptions(options, nil, nil)
	admission.ListImportSessions = list
	admission.ImportSessionListResponseBytes = responseBytes
	return composition.NewOwnerHTTP(admission)
}
