package book

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func TestBookReadRequiresConsistentCurrentParent(t *testing.T) {
	parent := account.Scope{ID: 1, Owner: 2, Venue: "BINANCE", Status: account.Active}
	base := Scope{ID: 3, AccountID: 1, Owner: 2, Venue: "BINANCE", Status: account.Active,
		ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY", SettlementAsset: "USDT"}
	for _, tc := range []struct {
		name   string
		change func(*Scope, *account.Scope)
		want   error
	}{
		{"active", func(*Scope, *account.Scope) {}, nil},
		{"cross parent", func(b *Scope, a *account.Scope) { b.AccountID = 9 }, account.ErrInvalidState},
		{"cross owner", func(b *Scope, a *account.Scope) { a.Owner = 9 }, account.ErrInvalidState},
		{"wrong product", func(b *Scope, a *account.Scope) { b.ProductFamily = "SPOT" }, account.ErrInvalidState},
		{"wrong mode", func(b *Scope, a *account.Scope) { b.PositionMode = "HEDGE" }, account.ErrInvalidState},
		{"wrong settlement", func(b *Scope, a *account.Scope) { b.SettlementAsset = "BTC" }, account.ErrInvalidState},
		{"parent blocked", func(b *Scope, a *account.Scope) { a.Status = account.DeletionPending; a.Generation = 1 }, account.ErrDeleted},
		{"book blocked", func(b *Scope, a *account.Scope) { b.Status = account.DeletionFailed; b.Generation = 1 }, account.ErrDeleted},
		{"archived book quarantined", func(b *Scope, a *account.Scope) { b.Status = account.Archived }, account.ErrArchived},
		{"archived parent quarantined", func(b *Scope, a *account.Scope) { a.Status = account.Archived }, account.ErrArchived},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, a := base, parent
			tc.change(&b, &a)
			if err := b.RequireRead(2, a); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
