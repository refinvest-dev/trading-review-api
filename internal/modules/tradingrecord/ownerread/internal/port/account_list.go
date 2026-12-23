package port

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
)

type AccountListItem struct {
	Scope accountstate.Scope
	View  ownerquery.Account
}

type AccountListSnapshot struct {
	Items []AccountListItem
	Total int64
}

// AccountListReader returns items and total from one owner-filtered statement snapshot.
type AccountListReader interface {
	ListAccounts(context.Context, ident.OwnerID, int64, int32) (AccountListSnapshot, error)
}

type AccountListTx func(context.Context, func(context.Context, AccountListReader) error) error
