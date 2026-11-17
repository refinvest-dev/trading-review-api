package account

import (
	"errors"
	"testing"
)

func TestAccountReadLifecycleAndZeroValue(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scope Scope
		owner OwnerID
		want  error
	}{
		{"active", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: Active,
		}, 2, nil},
		{"archived account stays readable", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: Archived,
		}, 2, nil},
		{"foreign", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: Active,
		}, 3, ErrNotOwned},
		{"zero", Scope{}, 2, ErrNotOwned},
		{"invalid identity", Scope{
			Owner:  2,
			Venue:  "BINANCE",
			Status: Active,
		}, 2, ErrInvalidState},
		{
			"pending",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     DeletionPending,
				Generation: 1,
			},
			2,
			ErrDeleted,
		},
		{
			"failed deletion remains blocked",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     DeletionFailed,
				Generation: 1,
			},
			2,
			ErrDeleted,
		},
		{
			"pending with zero generation",
			Scope{
				ID:     1,
				Owner:  2,
				Venue:  "BINANCE",
				Status: DeletionPending,
			},
			2,
			ErrInvalidState,
		},
		{
			"active with deletion generation",
			Scope{
				ID:         1,
				Owner:      2,
				Venue:      "BINANCE",
				Status:     Active,
				Generation: 1,
			},
			2,
			ErrInvalidState,
		},
		{"unknown status", Scope{
			ID:     1,
			Owner:  2,
			Venue:  "BINANCE",
			Status: "UNKNOWN",
		}, 2, ErrInvalidState},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.scope.RequireRead(tc.owner); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
