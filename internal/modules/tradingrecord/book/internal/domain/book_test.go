package domain

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func fixture(t *testing.T) (AccountParent, NewParams, time.Time) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	parent := AccountParent{
		ID:     1,
		Owner:  2,
		Venue:  "BINANCE",
		Status: lifecycle.Active,
	}

	return parent, NewParams{
		ID:              3,
		DisplayName:     "book",
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
		ReviewTimezone:  "Asia/Seoul",
	}, now
}

func TestBookCreationRestoreLegacyReferenceAndCopies(t *testing.T) {
	parent, params, now := fixture(t)
	b, err := New(parent, params, now)
	if err != nil {
		t.Fatal(err)
	}

	s, _ := b.Snapshot()
	if s.AccountID != parent.ID ||
		s.Owner != 2 ||
		s.Status != lifecycle.Active ||
		s.Version != 0 ||
		s.LatestLedgerRevisionID != nil ||
		s.DeletionGeneration != 0 {
		t.Fatal("invalid initial book")
	}

	uuid := "12345678-1234-4234-8234-123456789abc"
	s.LatestLedgerRevisionID = &uuid
	s.Version = 8
	restored, err := Restore(s)
	if err != nil {
		t.Fatal(err)
	}

	uuid = "mutated caller reference"
	out, _ := restored.Snapshot()
	if *out.LatestLedgerRevisionID != "12345678-1234-4234-8234-123456789abc" {
		t.Fatal("restore retained caller pointer")
	}

	*out.LatestLedgerRevisionID = "mutated returned reference"
	before, _ := restored.Snapshot()
	if _, err := restored.Rename("renamed", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	after, _ := restored.Snapshot()
	if after.Version != 8 ||
		after.ID != 3 ||
		after.AccountID != before.AccountID ||
		*after.LatestLedgerRevisionID != *before.LatestLedgerRevisionID {
		t.Fatal("rename changed stored identity/version/reference")
	}

	unchanged := after
	if changed, err := restored.Rename("renamed", now.Add(time.Hour)); changed || err != nil {
		t.Fatal("no-op rejected")
	}

	copy, _ := restored.Snapshot()
	if !reflect.DeepEqual(unchanged, copy) {
		t.Fatal("no-op changed metadata")
	}

	for _, bad := range []struct {
		name string
		at   time.Time
	}{{"", now.Add(time.Hour)}, {"next", now}} {
		if _, err := restored.Rename(bad.name, bad.at); err == nil {
			t.Fatal("invalid rename accepted")
		}

		copy, _ = restored.Snapshot()
		if !reflect.DeepEqual(unchanged, copy) {
			t.Fatal("failed rename mutated book")
		}
	}
}

func TestBookRejectsInvalidStateParentAndZeroValues(t *testing.T) {
	parent, params, now := fixture(t)
	b, _ := New(parent, params, now)
	base, _ := b.Snapshot()

	for name, change := range map[string]func(*bookstate.Snapshot){
		"identity":   func(s *bookstate.Snapshot) { s.ID = 0 },
		"parent":     func(s *bookstate.Snapshot) { s.AccountID = 0 },
		"owner":      func(s *bookstate.Snapshot) { s.Owner = 0 },
		"venue":      func(s *bookstate.Snapshot) { s.Venue = "OTHER" },
		"family":     func(s *bookstate.Snapshot) { s.ProductFamily = "INVERSE" },
		"mode":       func(s *bookstate.Snapshot) { s.PositionMode = "HEDGE" },
		"asset":      func(s *bookstate.Snapshot) { s.SettlementAsset = "OTHER" },
		"timezone":   func(s *bookstate.Snapshot) { s.ReviewTimezone = "Local" },
		"name":       func(s *bookstate.Snapshot) { s.DisplayName = "" },
		"generation": func(s *bookstate.Snapshot) { s.DeletionGeneration = 2 },
		"version":    func(s *bookstate.Snapshot) { s.Version = -1 },
		"time":       func(s *bookstate.Snapshot) { s.UpdatedAt = now.Add(-time.Second) },
		"legacy reference": func(s *bookstate.Snapshot) {
			id := "12345"
			s.LatestLedgerRevisionID = &id
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := base
			change(&s)
			if got, err := Restore(s); got != nil || !errors.Is(err, lifecycle.ErrInvalidState) {
				t.Fatal("invalid persisted book accepted")
			}
		})
	}

	for name, change := range map[string]func(*AccountParent){
		"zero":           func(p *AccountParent) { *p = AccountParent{} },
		"identity":       func(p *AccountParent) { p.ID = 0 },
		"owner":          func(p *AccountParent) { p.Owner = 0 },
		"venue":          func(p *AccountParent) { p.Venue = "OTHER" },
		"unknown status": func(p *AccountParent) { p.Status = "OTHER" },
	} {
		invalid := parent
		change(&invalid)
		if got, err := New(invalid, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
			t.Fatalf("invalid parent accepted: %s", name)
		}
	}

	for _, status := range []lifecycle.Status{lifecycle.Archived, lifecycle.DeletionPending, lifecycle.DeletionFailed} {
		inactive := parent
		inactive.Status = status
		if got, err := New(inactive, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
			t.Fatal("inactive parent accepted")
		}

		bs := base
		bs.Status = status
		if status != lifecycle.Archived {
			bs.DeletionGeneration = 1
		}

		stored, err := Restore(bs)
		if err != nil {
			t.Fatal(err)
		}

		if _, err = stored.Rename(bs.DisplayName, now); !errors.Is(err, lifecycle.ErrNotActive) {
			t.Fatal("inactive no-op accepted")
		}
	}

	params.ReviewTimezone = "Not/AZone"
	if got, err := New(parent, params, now); got != nil || !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid creation accepted")
	}

	var zero Book
	if _, err := zero.Snapshot(); !errors.Is(err, lifecycle.ErrInvalidState) {
		t.Fatal("zero book saved")
	}

	var nilBook *Book
	if _, err := nilBook.Snapshot(); !errors.Is(err, lifecycle.ErrInvalidState) {
		t.Fatal("nil book saved")
	}
}

func TestBookCreationDoesNotOrderIndependentMetadataClocks(t *testing.T) {
	parent, params, parentTime := fixture(t)
	earlier := parentTime.Add(-time.Microsecond)
	created, err := New(parent, params, earlier)
	if err != nil {
		t.Fatal("valid child metadata rejected by parent clock", err)
	}

	snapshot, err := created.Snapshot()
	if err != nil ||
		!snapshot.CreatedAt.Equal(earlier) ||
		!snapshot.UpdatedAt.Equal(earlier) ||
		snapshot.AccountID != parent.ID {
		t.Fatal("child clock was clamped or changed")
	}

	for _, at := range []time.Time{{}, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if value, err := New(parent, params, at); value != nil || !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid child metadata accepted")
		}
	}

	snapshot.UpdatedAt = snapshot.CreatedAt.Add(-time.Nanosecond)
	if value, err := Restore(snapshot); value != nil || !errors.Is(err, lifecycle.ErrInvalidState) {
		t.Fatal("own timestamp order no longer enforced")
	}
}
