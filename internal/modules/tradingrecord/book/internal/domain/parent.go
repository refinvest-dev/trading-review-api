package domain

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// AccountParent is the stored Account state that Book creation reads while the Account is locked.
// The Store checks the whole stored Account first; the value itself does not prove a current lock.
type AccountParent struct {
	ID     ident.AccountID
	Owner  ident.OwnerID
	Venue  string
	Status lifecycle.Status
}

func (p AccountParent) acceptsBook() bool {
	return p.ID > 0 && p.Owner > 0 && p.Venue == "BINANCE" && p.Status == lifecycle.Active
}
