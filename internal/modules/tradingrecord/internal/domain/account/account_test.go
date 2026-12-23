package account

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

func TestAccountCreationRestoreAndRename(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("offset", 9*3600))
	a, err := New(NewParams{
		ID:          41,
		Owner:       7,
		Venue:       "BINANCE",
		DisplayName: "  원문  ",
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	s, err := a.Snapshot()
	if err != nil ||
		s.ID != 41 ||
		s.Owner != 7 ||
		s.Status != lifecycle.Active ||
		s.Version != 0 ||
		s.DeletionGeneration != 0 ||
		s.DisplayName != "  원문  " ||
		!s.CreatedAt.Equal(now) ||
		s.CreatedAt.Nanosecond() != 123456789 ||
		s.CreatedAt.Location() != time.UTC {
		t.Fatal("invalid initial state or changed input precision")
	}

	s.Version = 12
	restored, err := Restore(s)
	if err != nil {
		t.Fatal(err)
	}

	changed, err := restored.Rename(s.DisplayName, now.Add(time.Hour))
	unchanged, _ := restored.Snapshot()
	if err != nil || changed || !reflect.DeepEqual(s, unchanged) {
		t.Fatal("no-op changed stored metadata")
	}

	if changed, err = restored.Rename("새 이름", now.Add(time.Second)); err != nil || !changed {
		t.Fatal("rename rejected")
	}

	current, _ := restored.Snapshot()
	if current.Version != 12 ||
		current.ID != s.ID ||
		current.Owner != s.Owner ||
		current.CreatedAt != s.CreatedAt ||
		current.DisplayName != "새 이름" {
		t.Fatal("rename changed identity or persistence version")
	}

	before := current

	for _, invalid := range []struct {
		name string
		at   time.Time
	}{{"", now.Add(2 * time.Second)}, {"valid", now}, {"valid", time.Time{}}} {
		if _, err := restored.Rename(invalid.name, invalid.at); err == nil {
			t.Fatal("invalid transition accepted")
		}

		after, _ := restored.Snapshot()
		if !reflect.DeepEqual(before, after) {
			t.Fatal("failed transition mutated account")
		}
	}

	s.DisplayName = "changed snapshot"
	if a.Name() != "  원문  " || restored.ID() != 41 {
		t.Fatal("snapshot leaked mutable state")
	}
}

func TestAccountRejectsInvalidCreationAndRestore(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a, _ := New(NewParams{
		ID:          1,
		Owner:       2,
		Venue:       "BINANCE",
		DisplayName: "name",
	}, now)
	base, _ := a.Snapshot()

	for name, change := range map[string]func(*accountstate.Snapshot){
		"ID":         func(s *accountstate.Snapshot) { s.ID = 0 },
		"owner":      func(s *accountstate.Snapshot) { s.Owner = -1 },
		"venue":      func(s *accountstate.Snapshot) { s.Venue = "OTHER" },
		"name":       func(s *accountstate.Snapshot) { s.DisplayName = "" },
		"version":    func(s *accountstate.Snapshot) { s.Version = -1 },
		"generation": func(s *accountstate.Snapshot) { s.DeletionGeneration = 1 },
		"status":     func(s *accountstate.Snapshot) { s.Status = "UNKNOWN" },
		"created":    func(s *accountstate.Snapshot) { s.CreatedAt = time.Time{} },
		"order":      func(s *accountstate.Snapshot) { s.UpdatedAt = s.CreatedAt.Add(-time.Nanosecond) },
	} {
		t.Run(name, func(t *testing.T) {
			s := base
			change(&s)
			if got, err := Restore(s); got != nil || !errors.Is(err, lifecycle.ErrInvalidState) {
				t.Fatal("invalid persistence accepted")
			}
		})
	}

	if got, err := New(NewParams{
		ID:          1,
		Owner:       2,
		Venue:       "BINANCE",
		DisplayName: "",
	}, now); got != nil ||
		!errors.Is(err, ErrInvalidInput) {
		t.Fatal("new input not distinguished from restore")
	}

	for _, status := range []lifecycle.Status{lifecycle.Archived, lifecycle.DeletionPending, lifecycle.DeletionFailed} {
		s := base
		s.Status = status
		if status != lifecycle.Archived {
			s.DeletionGeneration = 3
		}

		restored, err := Restore(s)
		if err != nil {
			t.Fatal(err)
		}

		if _, err = restored.Rename(s.DisplayName, now); !errors.Is(err, lifecycle.ErrNotActive) {
			t.Fatal("inactive no-op bypassed lifecycle")
		}
	}

	var zero Account
	if _, err := zero.Snapshot(); !errors.Is(err, lifecycle.ErrInvalidState) {
		t.Fatal("zero aggregate saved")
	}

	var absent *Account
	if _, err := absent.Snapshot(); !errors.Is(err, lifecycle.ErrInvalidState) {
		t.Fatal("nil aggregate saved")
	}
}
