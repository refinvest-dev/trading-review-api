package ownerquery

import (
	"context"
	"errors"
	"testing"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

type fakeReader struct {
	account persistence.AccountSnapshot
	book    persistence.BookSnapshot
	calls   int
}

func (f *fakeReader) Account(context.Context, account.OwnerID, account.ID) (persistence.AccountSnapshot, error) {
	f.calls++
	return f.account, nil
}

func (f *fakeReader) Book(context.Context, account.OwnerID, book.ID) (persistence.BookSnapshot, error) {
	f.calls++
	return f.book, nil
}

func TestInvalidIDsNeverReachPersistence(t *testing.T) {
	reader := &fakeReader{}
	service := New(reader)

	for _, id := range []string{"", "0", "-1", "01", "+1", "9223372036854775808", "1.0", " 1"} {
		for _, request := range []query.Request{{OwnerID: "2", ResourceID: id}, {OwnerID: id, ResourceID: "3"}} {
			if _, err := service.Account(context.Background(), request); !errors.Is(err, query.ErrInvalidArgument) {
				t.Fatal("bad ID reached account persistence")
			}

			if _, err := service.Book(context.Background(), request); !errors.Is(err, query.ErrInvalidArgument) {
				t.Fatal("bad ID reached book persistence")
			}
		}
	}

	if reader.calls != 0 {
		t.Fatal("invalid IDs used persistence")
	}
}

func TestInconsistentSnapshotNeverReturnsPayload(t *testing.T) {
	reader := &fakeReader{
		account: persistence.AccountSnapshot{
			Found: true,
			Scope: account.Scope{
				ID:     3,
				Owner:  9,
				Venue:  "BINANCE",
				Status: account.Active,
			},
			View: query.Account{DisplayName: "private"},
		},
	}
	service := New(reader)
	view, err := service.Account(context.Background(), query.Request{OwnerID: "2", ResourceID: "3"})
	if !errors.Is(err, query.ErrNotFound) || view.DisplayName != "" {
		t.Fatal("foreign account payload escaped")
	}

	reader.book = persistence.BookSnapshot{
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
	bookView, err := service.Book(context.Background(), query.Request{OwnerID: "2", ResourceID: "3"})
	if !errors.Is(err, query.ErrUnavailable) || bookView.DisplayName != "" {
		t.Fatal("inconsistent parent payload escaped")
	}
}
