package tradingrecord

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/composition"
	"net/http"
)

// NewAccountDeletionHTTP prepares the isolated Account DELETE with the proposed
// authority profile. The caller drains requests before closing the authority client.
func NewAccountDeletionHTTP(options OwnerQueryAdmissionOptions, execute accountdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	return composition.NewAccountDeletionHTTP(ownerAdmissionOptions(options, nil, nil), execute)
}
