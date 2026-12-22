package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

// NewRawArtifactDeletionHTTP prepares the isolated Raw-only DELETE handler with
// the ADR-098 delegation profile. The caller drains requests before close.
func NewRawArtifactDeletionHTTP(options OwnerQueryAdmissionOptions, execute artifactdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewRawArtifactDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}
