package postgres

import (
	"errors"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func storedBook() bookstate.Snapshot {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return bookstate.Snapshot{
		ID: 3, AccountID: 1, Owner: 2, Venue: "BINANCE", DisplayName: "book",
		ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY", SettlementAsset: "USDT", ReviewTimezone: "Asia/Seoul",
		Status: lifecycle.Active, CreatedAt: at, UpdatedAt: at,
	}
}

func TestBookParentKeepsStoredIdentityAndStatus(t *testing.T) {
	for _, status := range []lifecycle.Status{lifecycle.Active, lifecycle.Archived} {
		row := storedBook()
		row.Status = status

		got, err := bookParent(row)
		want := domain.BookParent{
			ID: 3, Owner: 2, Venue: "BINANCE", ProductFamily: "LINEAR_PERPETUAL",
			PositionMode: "ONE_WAY", SettlementAsset: "USDT", Status: status,
		}
		if err != nil || got != want {
			t.Fatalf("%s parent changed: got %+v err %v", status, got, err)
		}
	}
}

func TestBookParentRejectsInvalidStoredBook(t *testing.T) {
	for name, change := range map[string]func(*bookstate.Snapshot){
		"metadata":          func(s *bookstate.Snapshot) { s.DisplayName = "" },
		"generation":        func(s *bookstate.Snapshot) { s.DeletionGeneration = 1 },
		"time order":        func(s *bookstate.Snapshot) { s.UpdatedAt = s.CreatedAt.Add(-time.Second) },
		"unlisted timezone": func(s *bookstate.Snapshot) { s.ReviewTimezone = "Not/AZone" },
	} {
		t.Run(name, func(t *testing.T) {
			row := storedBook()
			change(&row)
			if got, err := bookParent(row); got != (domain.BookParent{}) || !errors.Is(err, command.ErrIntegrity) {
				t.Fatalf("invalid stored Book accepted: got %+v err %v", got, err)
			}
		})
	}
}
