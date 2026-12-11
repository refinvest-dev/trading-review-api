package account

import (
	"context"
	"errors"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func TestInvalidIDsNeverReachPersistence(t *testing.T) {
	getter := NewGetter(func(context.Context, account.OwnerID, account.ID) (persistence.AccountSnapshot, error) {
		t.Fatal("invalid IDs used persistence")
		return persistence.AccountSnapshot{}, nil
	})

	for _, id := range []string{"", "0", "-1", "01", "+1", "9223372036854775808", "1.0", " 1"} {
		for _, request := range []query.Request{{OwnerID: "2", ResourceID: id}, {OwnerID: id, ResourceID: "3"}} {
			if _, err := getter.Get(context.Background(), request); !errors.Is(err, query.ErrInvalidArgument) {
				t.Fatalf("Get(%+v): got %v, want invalid argument", request, err)
			}
		}
	}
}

func TestInconsistentSnapshotNeverReturnsPayload(t *testing.T) {
	snapshot := persistence.AccountSnapshot{
		Found: true,
		Scope: account.Scope{
			ID:     3,
			Owner:  9,
			Venue:  "BINANCE",
			Status: account.Active,
		},
		View: query.Account{DisplayName: "private"},
	}
	service := NewGetter(func(context.Context, account.OwnerID, account.ID) (persistence.AccountSnapshot, error) {
		return snapshot, nil
	})
	view, err := service.Get(context.Background(), query.Request{OwnerID: "2", ResourceID: "3"})
	if !errors.Is(err, query.ErrNotFound) || view.DisplayName != "" {
		t.Fatal("foreign account payload escaped")
	}
}
