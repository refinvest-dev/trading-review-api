package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func storedAccount() accountstate.Snapshot {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return accountstate.Snapshot{
		ID: 1, Owner: 2, Venue: "BINANCE", DisplayName: "account",
		Status: lifecycle.Active, CreatedAt: at, UpdatedAt: at,
	}
}

func TestAccountParentKeepsStoredIdentityAndStatus(t *testing.T) {
	for _, status := range []lifecycle.Status{lifecycle.Active, lifecycle.Archived} {
		row := storedAccount()
		row.Status = status

		got, err := accountParent(row)
		if want := (domain.AccountParent{ID: 1, Owner: 2, Venue: "BINANCE", Status: status}); err != nil || got != want {
			t.Fatalf("%s parent changed: got %+v err %v", status, got, err)
		}
	}
}

func TestAccountParentRejectsInvalidStoredAccount(t *testing.T) {
	for name, change := range map[string]func(*accountstate.Snapshot){
		"metadata":   func(s *accountstate.Snapshot) { s.DisplayName = "" },
		"generation": func(s *accountstate.Snapshot) { s.DeletionGeneration = 1 },
		"time order": func(s *accountstate.Snapshot) { s.UpdatedAt = s.CreatedAt.Add(-time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			row := storedAccount()
			change(&row)
			if got, err := accountParent(row); got != (domain.AccountParent{}) || !errors.Is(err, command.ErrIntegrity) {
				t.Fatalf("invalid stored Account accepted: got %+v err %v", got, err)
			}
		})
	}
}
