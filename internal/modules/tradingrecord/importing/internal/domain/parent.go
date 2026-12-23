package domain

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// BookParent is the stored Book state that Import reads while the Book is locked.
// The Store checks the whole stored Book first; the value itself does not prove a current lock.
type BookParent struct {
	ID              ident.BookID
	Owner           ident.OwnerID
	Venue           string
	ProductFamily   string
	PositionMode    string
	SettlementAsset string
	Status          lifecycle.Status
}

func (p BookParent) acceptsSession() bool {
	return p.ID > 0 && p.Owner > 0 && p.Status == lifecycle.Active
}
