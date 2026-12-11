package book

import (
	"context"
	"errors"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func TestInvalidIDsNeverReachPersistence(t *testing.T) {
	getter := NewGetter(func(context.Context, account.OwnerID, book.ID) (persistence.BookSnapshot, error) {
		t.Fatal("invalid IDs used persistence")
		return persistence.BookSnapshot{}, nil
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
	snapshot := persistence.BookSnapshot{
		Found:       true,
		ParentFound: true,
		Scope: book.Scope{
			ID:              3,
			AccountID:       1,
			Owner:           2,
			Venue:           "BINANCE",
			Status:          account.Active,
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
		},
		Parent: account.Scope{
			ID:     9,
			Owner:  2,
			Venue:  "BINANCE",
			Status: account.Active,
		},
		View: query.Book{DisplayName: "private"},
	}
	service := NewGetter(func(context.Context, account.OwnerID, book.ID) (persistence.BookSnapshot, error) {
		return snapshot, nil
	})
	bookView, err := service.Get(context.Background(), query.Request{OwnerID: "2", ResourceID: "3"})
	if !errors.Is(err, query.ErrUnavailable) || bookView.DisplayName != "" {
		t.Fatal("inconsistent parent payload escaped")
	}
}
