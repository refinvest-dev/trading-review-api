// Package domain owns the policy that decides which stored Books an owner may read.
package domain

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// BookScope is a value snapshot of one read, not a reusable authorization token.
type BookScope struct {
	ID              ident.BookID
	AccountID       ident.AccountID
	Owner           ident.OwnerID
	Venue           string
	Status          lifecycle.Status
	Generation      int64
	ProductFamily   string
	PositionMode    string
	SettlementAsset string
}

func (s BookScope) RequireRead(owner ident.OwnerID, parent accountstate.Scope) error {
	if owner <= 0 || s.Owner != owner {
		return lifecycle.ErrNotOwned
	}
	if s.ID <= 0 || s.AccountID <= 0 || s.Venue != "BINANCE" {
		return lifecycle.ErrInvalidState
	}

	if s.ProductFamily != "LINEAR_PERPETUAL" || s.PositionMode != "ONE_WAY" || s.SettlementAsset != "USDT" {
		return lifecycle.ErrInvalidState
	}

	if s.AccountID != parent.ID || s.Owner != parent.Owner || s.Venue != parent.Venue {
		return lifecycle.ErrInvalidState
	}

	if err := lifecycle.Validate(s.Status, s.Generation); err != nil {
		return err
	}

	if err := parent.RequireRead(owner); err != nil {
		return err
	}

	if s.Status == lifecycle.DeletionPending || s.Status == lifecycle.DeletionFailed {
		return lifecycle.ErrDeleted
	}

	// ADR-083 permits ACTIVE/ARCHIVED metadata reads only; write admission is separate.
	return nil
}
