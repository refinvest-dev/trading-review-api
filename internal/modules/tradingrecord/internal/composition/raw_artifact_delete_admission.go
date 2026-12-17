package composition

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/rawdelete"
)

func NewRawArtifactDeletionHTTP(options OwnerAdmissionOptions, execute artifactdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteArtifact = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := rawdelete.New(gate.DeleteArtifactInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}
