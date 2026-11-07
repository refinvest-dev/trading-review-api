// Package book owns the immutable Account/Book chain and the Book read policy.
package book

import "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"

type ID int64

type Scope struct {
	ID                                           ID
	AccountID                                    account.ID
	Owner                                        account.OwnerID
	Venue                                        string
	Status                                       account.Status
	Generation                                   int64
	ProductFamily, PositionMode, SettlementAsset string
}

func (s Scope) RequireRead(owner account.OwnerID, parent account.Scope) error {
	if owner <= 0 || s.Owner != owner {
		return account.ErrNotOwned
	}
	if s.ID <= 0 || s.AccountID <= 0 || s.Venue != "BINANCE" {
		return account.ErrInvalidState
	}
	if s.ProductFamily != "LINEAR_PERPETUAL" || s.PositionMode != "ONE_WAY" || s.SettlementAsset != "USDT" {
		return account.ErrInvalidState
	}
	if s.AccountID != parent.ID || s.Owner != parent.Owner || s.Venue != parent.Venue {
		return account.ErrInvalidState
	}
	if err := account.ValidateLifecycle(s.Status, s.Generation); err != nil {
		return err
	}
	if err := parent.RequireRead(owner); err != nil {
		return err
	}
	if s.Status == account.DeletionPending || s.Status == account.DeletionFailed {
		return account.ErrDeleted
	}
	// No archive command or approved Book archival read policy exists in this slice.
	if s.Status == account.Archived || parent.Status == account.Archived {
		return account.ErrArchived
	}
	return nil
}
