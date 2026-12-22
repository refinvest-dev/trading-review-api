package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importartifact"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// NewImportArtifactUploadHTTP prepares an isolated ADR-095 upload handler.
// Admission MaxInFlight bounds concurrent multipart buffers. The owner must
// stop admission and join all requests before closing the handler.
func (m *Module) NewImportArtifactUploadHTTP(
	runner *database.Runner, admission OwnerQueryAdmissionOptions, options importing.LocalUploadOptions,
) (http.Handler, func() error, error) {
	if m == nil {
		return nil, nil, importartifact.ErrUnavailable
	}
	return composition.NewImportArtifactUploadHTTP(m.pool, runner, ownerAdmissionOptions(admission, nil, nil), options)
}
