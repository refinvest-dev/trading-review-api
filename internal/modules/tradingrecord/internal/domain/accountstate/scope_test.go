package accountstate

import (
	"errors"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func TestAccountReadLifecycleAndZeroValue(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scope Scope
		owner ident.OwnerID
		want  error
	}{
		{"active", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		}, 2, nil},
		{"archived account stays readable", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: lifecycle.Archived,
		}, 2, nil},
		{"foreign", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		}, 3, lifecycle.ErrNotOwned},
		{"zero", Scope{}, 2, lifecycle.ErrNotOwned},
		{"invalid identity", Scope{
			Owner:  2,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		}, 2, lifecycle.ErrInvalidState},
		{
			"pending",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     lifecycle.DeletionPending,
				Generation: 1,
			},
			2,
			lifecycle.ErrDeleted,
		},
		{
			"failed deletion remains blocked",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     lifecycle.DeletionFailed,
				Generation: 1,
			},
			2,
			lifecycle.ErrDeleted,
		},
		{
			"pending with zero generation",
			Scope{
				ID:     1,
				Owner:  2,
				Venue:  "BINANCE",
				Status: lifecycle.DeletionPending,
			},
			2,
			lifecycle.ErrInvalidState,
		},
		{
			"active with deletion generation",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     lifecycle.Active,
				Generation: 1,
			},
			2,
			lifecycle.ErrInvalidState,
		},
		{"unknown status", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: "UNKNOWN",
		}, 2, lifecycle.ErrInvalidState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.scope.RequireRead(tc.owner); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
