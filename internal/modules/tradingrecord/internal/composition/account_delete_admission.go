package composition

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/subtreedelete"
)

func NewAccountDeletionHTTP(options OwnerAdmissionOptions, execute accountdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteAccount = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := subtreedelete.NewAccount(gate.DeleteAccountInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}
	return handler, close, nil
}
