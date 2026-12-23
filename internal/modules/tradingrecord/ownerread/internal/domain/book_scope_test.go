package domain

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func TestBookReadRequiresConsistentCurrentParent(t *testing.T) {
	parent := accountstate.Scope{
		ID:     1,
		Owner:  2,
		Venue:  "BINANCE",
		Status: lifecycle.Active,
	}
	base := BookScope{
		ID:              3,
		AccountID:       1,
		Owner:           2,
		Venue:           "BINANCE",
		Status:          lifecycle.Active,
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
	}

	cases := []struct {
		name   string
		change func(*BookScope, *accountstate.Scope)
		want   error
	}{
		{name: "active", change: func(*BookScope, *accountstate.Scope) {}},
		{
			name:   "cross parent",
			change: func(b *BookScope, a *accountstate.Scope) { b.AccountID = 9 },
			want:   lifecycle.ErrInvalidState,
		},
		{
			name:   "cross owner",
			change: func(b *BookScope, a *accountstate.Scope) { a.Owner = 9 },
			want:   lifecycle.ErrInvalidState,
		},
		{
			name:   "wrong product",
			change: func(b *BookScope, a *accountstate.Scope) { b.ProductFamily = "SPOT" },
			want:   lifecycle.ErrInvalidState,
		},
		{
			name:   "wrong mode",
			change: func(b *BookScope, a *accountstate.Scope) { b.PositionMode = "HEDGE" },
			want:   lifecycle.ErrInvalidState,
		},
		{
			name:   "wrong settlement",
			change: func(b *BookScope, a *accountstate.Scope) { b.SettlementAsset = "BTC" },
			want:   lifecycle.ErrInvalidState,
		},
		{
			name: "parent blocked",
			change: func(b *BookScope, a *accountstate.Scope) {
				a.Status, a.Generation = lifecycle.DeletionPending, 1
			},
			want: lifecycle.ErrDeleted,
		},
		{
			name: "book blocked",
			change: func(b *BookScope, a *accountstate.Scope) {
				b.Status, b.Generation = lifecycle.DeletionFailed, 1
			},
			want: lifecycle.ErrDeleted,
		},
		{
			name:   "archived book metadata",
			change: func(b *BookScope, a *accountstate.Scope) { b.Status = lifecycle.Archived },
		},
		{
			name:   "archived parent metadata",
			change: func(b *BookScope, a *accountstate.Scope) { a.Status = lifecycle.Archived },
		},
		{
			name: "both archived metadata",
			change: func(b *BookScope, a *accountstate.Scope) {
				b.Status, a.Status = lifecycle.Archived, lifecycle.Archived
			},
		},
		{
			name: "archived book under deleted parent",
			change: func(b *BookScope, a *accountstate.Scope) {
				b.Status = lifecycle.Archived
				a.Status, a.Generation = lifecycle.DeletionPending, 1
			},
			want: lifecycle.ErrDeleted,
		},
		{
			name: "deleted book under archived parent",
			change: func(b *BookScope, a *accountstate.Scope) {
				a.Status = lifecycle.Archived
				b.Status, b.Generation = lifecycle.DeletionFailed, 1
			},
			want: lifecycle.ErrDeleted,
		},
		{
			name: "invalid archived generation",
			change: func(b *BookScope, a *accountstate.Scope) {
				b.Status, b.Generation = lifecycle.Archived, 1
			},
			want: lifecycle.ErrInvalidState,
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
