package owneradmission

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

// DeleteBook accepts only Book ID and key from the inbound decoder. The admission
// gate supplies the verified owner and current authority revision.
type DeleteBook func(context.Context, Request, func() (bookdelete.Input, error)) (bookdelete.Receipt, error)
