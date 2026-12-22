package composition

import (
	"net/http"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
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
	handler, err := deletion.NewAccountHTTP(gate.DeleteAccountInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}
	return handler, close, nil
}

func NewBookDeletionAuthority(options OwnerAdmissionOptions, execute bookdelete.Execute) (owneradmission.DeleteBook, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteBook = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}

	return gate.DeleteBookInput, close, nil
}

func NewSessionDeletionHTTP(options OwnerAdmissionOptions, execute sessiondelete.ExecuteAuthorized) (http.Handler, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteImportSession = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := deletion.NewSessionHTTP(gate.DeleteImportSessionInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}

func NewRawArtifactDeletionHTTP(options OwnerAdmissionOptions, execute artifactdelete.ExecuteAuthorized) (http.Handler, func(), error) {
	if execute == nil {
		return nil, nil, owneradmission.ErrConfig
	}
	options.DeleteArtifact = execute
	gate, close, err := prepareOwnerAdmission(options)
	if err != nil {
		return nil, nil, err
	}
	handler, err := deletion.NewRawArtifactHTTP(gate.DeleteArtifactInput, options.RequestTimeout)
	if err != nil {
		close()
		return nil, nil, err
	}

	return handler, close, nil
}
