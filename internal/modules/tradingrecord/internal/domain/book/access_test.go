package book

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func TestBookReadRequiresConsistentCurrentParent(t *testing.T) {
	parent := account.Scope{
		ID:     1,
		Owner:  2,
		Venue:  "BINANCE",
		Status: account.Active,
	}
	base := Scope{
		ID:              3,
		AccountID:       1,
		Owner:           2,
		Venue:           "BINANCE",
		Status:          account.Active,
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
	}

	cases := []struct {
		name   string
		change func(*Scope, *account.Scope)
		want   error
	}{
		{name: "active", change: func(*Scope, *account.Scope) {}},
		{
			name:   "cross parent",
			change: func(b *Scope, a *account.Scope) { b.AccountID = 9 },
			want:   account.ErrInvalidState,
		},
		{
			name:   "cross owner",
			change: func(b *Scope, a *account.Scope) { a.Owner = 9 },
			want:   account.ErrInvalidState,
		},
		{
			name:   "wrong product",
			change: func(b *Scope, a *account.Scope) { b.ProductFamily = "SPOT" },
			want:   account.ErrInvalidState,
		},
		{
			name:   "wrong mode",
			change: func(b *Scope, a *account.Scope) { b.PositionMode = "HEDGE" },
			want:   account.ErrInvalidState,
		},
		{
			name:   "wrong settlement",
			change: func(b *Scope, a *account.Scope) { b.SettlementAsset = "BTC" },
			want:   account.ErrInvalidState,
		},
		{
			name: "parent blocked",
			change: func(b *Scope, a *account.Scope) {
				a.Status, a.Generation = account.DeletionPending, 1
			},
			want: account.ErrDeleted,
		},
		{
			name: "book blocked",
			change: func(b *Scope, a *account.Scope) {
				b.Status, b.Generation = account.DeletionFailed, 1
			},
			want: account.ErrDeleted,
		},
		{
			name:   "archived book metadata",
			change: func(b *Scope, a *account.Scope) { b.Status = account.Archived },
		},
		{
			name:   "archived parent metadata",
			change: func(b *Scope, a *account.Scope) { a.Status = account.Archived },
		},
		{
			name: "both archived metadata",
			change: func(b *Scope, a *account.Scope) {
				b.Status, a.Status = account.Archived, account.Archived
			},
		},
		{
			name: "archived book under deleted parent",
			change: func(b *Scope, a *account.Scope) {
				b.Status = account.Archived
				a.Status, a.Generation = account.DeletionPending, 1
			},
			want: account.ErrDeleted,
		},
		{
			name: "deleted book under archived parent",
			change: func(b *Scope, a *account.Scope) {
				a.Status = account.Archived
				b.Status, b.Generation = account.DeletionFailed, 1
			},
			want: account.ErrDeleted,
		},
		{
			name: "invalid archived generation",
			change: func(b *Scope, a *account.Scope) {
				b.Status, b.Generation = account.Archived, 1
			},
			want: account.ErrInvalidState,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, a := base, parent
			tc.change(&b, &a)

			if err := b.RequireRead(2, a); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
