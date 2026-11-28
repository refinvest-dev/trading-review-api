package owneradmission

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
)

// AccountListQuery contains input only; owner identity is established by admission.
type AccountListQuery struct {
	Page int64
	Size int32
}

// AccountLister is separate from the two metadata reads; their scope grants no list permission.
type AccountLister interface {
	ListAccounts(context.Context, Request, AccountListQuery) (ownerquery.AccountPage, error)
}
