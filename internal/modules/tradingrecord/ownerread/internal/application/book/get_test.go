package book

import (
	"context"
	"errors"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

func TestInvalidIDsNeverReachPersistence(t *testing.T) {
	getter := NewGetter(func(context.Context, ident.OwnerID, ident.BookID) (port.BookSnapshot, error) {
		t.Fatal("invalid IDs used persistence")
		return port.BookSnapshot{}, nil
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
	snapshot := port.BookSnapshot{
		Found:       true,
		ParentFound: true,
		Scope: domain.BookScope{
			ID:              3,
			AccountID:       1,
			Owner:           2,
			Venue:           "BINANCE",
			Status:          lifecycle.Active,
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
		},
		Parent: accountstate.Scope{
			ID:     9,
			Owner:  2,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		},
		View: query.Book{DisplayName: "private"},
	}
	service := NewGetter(func(context.Context, ident.OwnerID, ident.BookID) (port.BookSnapshot, error) {
		return snapshot, nil
	})
	bookView, err := service.Get(context.Background(), query.Request{OwnerID: "2", ResourceID: "3"})
	if !errors.Is(err, query.ErrUnavailable) || bookView.DisplayName != "" {
		t.Fatal("inconsistent parent payload escaped")
	}
}
