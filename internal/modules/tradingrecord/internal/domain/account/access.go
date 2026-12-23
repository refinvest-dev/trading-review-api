// Package account owns the Account Aggregate and its read access policy.
package account

import (
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

// Scope is a value snapshot, not a reusable authorization token or a complete write Aggregate.
type Scope struct {
	ID         ident.AccountID
	Owner      ident.OwnerID
	Venue      string
	Status     lifecycle.Status
	Generation int64
}

func (s Scope) RequireRead(owner ident.OwnerID) error {
	if owner <= 0 || s.Owner != owner {
		return lifecycle.ErrNotOwned
	}
	if s.ID <= 0 || s.Venue != "BINANCE" {
		return lifecycle.ErrInvalidState
	}

	if err := lifecycle.Validate(s.Status, s.Generation); err != nil {
		return err
	}

	if s.Status == lifecycle.DeletionPending || s.Status == lifecycle.DeletionFailed {
		return lifecycle.ErrDeleted
	}

	return nil
}
