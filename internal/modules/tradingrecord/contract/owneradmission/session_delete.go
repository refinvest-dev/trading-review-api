package owneradmission

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
)

// DeleteImportSession admits one ImportSession deletion after authentication and
// current authority. The decode callback runs only after both are accepted.
type DeleteImportSession func(context.Context, Request, func() (sessiondelete.Input, error)) (sessiondelete.Receipt, error)
