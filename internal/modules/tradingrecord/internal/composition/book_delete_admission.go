package composition

import (
	"net/http"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	bookhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/bookdelete"
)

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

func NewBookDeletionHTTP(admit owneradmission.DeleteBook, timeout time.Duration) (http.Handler, error) {
	handler, err := bookhttp.New(admit, timeout)
	if err != nil {
		return nil, err
	}
	return handler, nil
}
