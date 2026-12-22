package tradingrecord

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
)

// NewSessionDeletionHTTP prepares the isolated ImportSession DELETE handler with
// its own authority client. It mounts no other route.
func NewSessionDeletionHTTP(options OwnerQueryAdmissionOptions, execute sessiondelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewSessionDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}
