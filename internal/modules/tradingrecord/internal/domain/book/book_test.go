package book

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
)

func fixture(t *testing.T) (*account.Account, NewParams, time.Time) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	parent, err := account.New(account.NewParams{
		ID:          1,
		Owner:       2,
		Venue:       "BINANCE",
		DisplayName: "account",
	}, now)
	if err != nil {
		t.Fatal(err)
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
	if s.AccountID != parent.ID() ||
		s.Owner != 2 ||
		s.Status != account.Active ||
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

	for name, change := range map[string]func(*Snapshot){
		"identity":   func(s *Snapshot) { s.ID = 0 },
		"parent":     func(s *Snapshot) { s.AccountID = 0 },
		"owner":      func(s *Snapshot) { s.Owner = 0 },
		"venue":      func(s *Snapshot) { s.Venue = "OTHER" },
		"family":     func(s *Snapshot) { s.ProductFamily = "INVERSE" },
		"mode":       func(s *Snapshot) { s.PositionMode = "HEDGE" },
		"asset":      func(s *Snapshot) { s.SettlementAsset = "OTHER" },
		"timezone":   func(s *Snapshot) { s.ReviewTimezone = "Local" },
		"name":       func(s *Snapshot) { s.DisplayName = "" },
		"generation": func(s *Snapshot) { s.DeletionGeneration = 2 },
		"version":    func(s *Snapshot) { s.Version = -1 },
		"time":       func(s *Snapshot) { s.UpdatedAt = now.Add(-time.Second) },
		"legacy reference": func(s *Snapshot) {
			id := "12345"
			s.LatestLedgerRevisionID = &id
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := base
			change(&s)
			if got, err := Restore(s); got != nil || !errors.Is(err, account.ErrInvalidState) {
				t.Fatal("invalid persisted book accepted")
			}
		})
	}

	var absent *account.Account
	if got, err := New(absent, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
		t.Fatal("nil parent accepted")
	}

	for _, status := range []account.Status{account.Archived, account.DeletionPending, account.DeletionFailed} {
		s, _ := parent.Snapshot()
		s.Status = status
		if status != account.Archived {
			s.DeletionGeneration = 1
		}

		p, err := account.Restore(s)
		if err != nil {
			t.Fatal(err)
		}

		if got, err := New(p, params, now); got != nil || !errors.Is(err, ErrInvalidParent) {
			t.Fatal("inactive parent accepted")
		}

		bs := base
		bs.Status = status
		bs.DeletionGeneration = s.DeletionGeneration
		stored, err := Restore(bs)
		if err != nil {
			t.Fatal(err)
		}

		if _, err = stored.Rename(bs.DisplayName, now); !errors.Is(err, account.ErrNotActive) {
			t.Fatal("inactive no-op accepted")
		}
	}

	params.ReviewTimezone = "Not/AZone"
	if got, err := New(parent, params, now); got != nil || !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid creation accepted")
	}

	var zero Book
	if _, err := zero.Snapshot(); !errors.Is(err, account.ErrInvalidState) {
		t.Fatal("zero book saved")
	}

	var nilBook *Book
	if _, err := nilBook.Snapshot(); !errors.Is(err, account.ErrInvalidState) {
		t.Fatal("nil book saved")
	}
}

func TestTimezoneIndexIsPinnedAndHasNoEnvironmentFallback(t *testing.T) {
	digest := sha256.Sum256([]byte(ianaNames))
	if hex.EncodeToString(digest[:]) != "f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738" ||
		len(strings.Fields(ianaNames)) != 598 {
		t.Fatal("timezone name index changed without review")
	}

	for _, name := range []string{"UTC", "Asia/Seoul", "America/New_York", "Etc/UTC"} {
		if !ValidReviewTimezone(name) {
			t.Fatal("valid named zone rejected")
		}
	}

	for _, name := range []string{"", "Local", "UTC+09:00", "Asia/Seoul\nUTC", "../Asia/Seoul", "Not/AZone"} {
		if ValidReviewTimezone(name) {
			t.Fatal("non-catalog zone accepted")
		}
	}

	t.Setenv("ZONEINFO", "private-nonexistent-source")
	if !ValidReviewTimezone("Asia/Seoul") {
		t.Fatal("domain timezone validation performed runtime I/O")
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
		snapshot.AccountID != parent.ID() {
		t.Fatal("child clock was clamped or changed")
	}

	for _, at := range []time.Time{{}, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if value, err := New(parent, params, at); value != nil || !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid child metadata accepted")
		}
	}

	snapshot.UpdatedAt = snapshot.CreatedAt.Add(-time.Nanosecond)
	if value, err := Restore(snapshot); value != nil || !errors.Is(err, account.ErrInvalidState) {
		t.Fatal("own timestamp order no longer enforced")
	}
}
