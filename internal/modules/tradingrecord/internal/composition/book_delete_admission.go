package composition

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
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
