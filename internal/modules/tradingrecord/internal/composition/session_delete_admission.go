package composition

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/subtreedelete"
)

func NewSessionDeletionHTTP(options OwnerAdmissionOptions, execute sessiondelete.ExecuteAuthorized) (http.Handler, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteImportSession = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := subtreedelete.NewImportSession(gate.DeleteImportSessionInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}
