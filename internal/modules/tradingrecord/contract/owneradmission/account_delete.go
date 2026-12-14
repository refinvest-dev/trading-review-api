package owneradmission

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountdelete"
)

// DeleteAccount obtains the owner and current policy revision from admission.
type DeleteAccount func(context.Context, Request, func() (accountdelete.Input, error)) (accountdelete.Receipt, error)
