package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/account/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

var instant = time.Date(2026, 11, 16, 1, 2, 3, 456789000, time.UTC)

func input() command.Command {
	return command.Command{
		OwnerID:     "11",
		Venue:       "BINANCE",
		DisplayName: "한글 account",
		Key:         "request-1",
	}
}

type fakeStore struct {
	lookup, claim port.AccountCreationClaim
	loaded        *account.Account
	insert        func(*account.Account) (*account.Account, error)
	completeErr   error
	calls         []string
}

func (f *fakeStore) LockOwnerAuthority(_ context.Context, owner ident.OwnerID, revision int64) error {
	f.calls = append(f.calls, "authority")
	if owner != 11 || revision != 7 {
		return command.ErrAuthorityUnavailable
	}
	return nil
}

func (f *fakeStore) Lookup(context.Context, ident.OwnerID, string) (port.AccountCreationClaim, error) {
	f.calls = append(f.calls, "lookup")
	return f.lookup, nil
}

func (f *fakeStore) Claim(context.Context, ident.OwnerID, string, string) (port.AccountCreationClaim, error) {
	f.calls = append(f.calls, "claim")
	return f.claim, nil
}

func (f *fakeStore) LoadByID(context.Context, ident.OwnerID, ident.AccountID) (*account.Account, error) {
	f.calls = append(f.calls, "load")
	return f.loaded, nil
}

func (f *fakeStore) Insert(_ context.Context, a *account.Account) (*account.Account, error) {
	f.calls = append(f.calls, "insert")
	if f.insert != nil {
		return f.insert(a)
	}

	return a, nil
}

func (f *fakeStore) Complete(context.Context, ident.OwnerID, string, ident.AccountID) error {
	f.calls = append(f.calls, "complete")
	return f.completeErr
}

func restored(t *testing.T, status lifecycle.Status, generation int64) *account.Account {
	t.Helper()
	a, err := account.Restore(accountstate.Snapshot{
		ID:                 21,
		Owner:              11,
		Venue:              "BINANCE",
		DisplayName:        "current metadata",
		Status:             status,
		DeletionGeneration: generation,
		CreatedAt:          instant,
		UpdatedAt:          instant,
		Version:            3,
	})
	if err != nil {
		t.Fatal(err)
	}

	return a
}

func TestFingerprintAndKeyCompatibility(t *testing.T) {
	if got := fingerprint("BINANCE", "한글 account"); got != "f38b3f15a266ba192070f5f5bfe13fbace3bc8bb56f5ce213209ff293a174f72" {
		t.Fatal(got)
	}

	for _, pair := range [][2]string{{"é", "e\u0301"}, {"name", " name"}, {"ab:c", "a:bc"}} {
		if fingerprint("BINANCE", pair[0]) == fingerprint("BINANCE", pair[1]) {
			t.Fatal("distinct raw inputs collapsed")
		}
	}

	if fingerprint("ab", "c") == fingerprint("a", "bc") {
		t.Fatal("length prefix missing")
	}

	for _, key := range []string{"a", "AZaz09._~-", strings.Repeat("a", 128)} {
		if !command.ValidKey(key) {
			t.Fatal("valid key rejected")
		}
	}

	for _, key := range []string{"", strings.Repeat("a", 129), "a b", "한글", "a\n", "a/", "a\x00"} {
		if command.ValidKey(key) {
			t.Fatal("invalid key accepted")
		}
	}
}

func TestExecuteCreationAndCommitBoundary(t *testing.T) {
	for _, phase := range []string{"success", "preflight commit", "creation commit", "insert", "complete"} {
		t.Run(phase, func(t *testing.T) {
			cause := errors.New("synthetic failure")
			f := &fakeStore{
				lookup: port.AccountCreationClaim{New: true},
				claim:  port.AccountCreationClaim{New: true},
			}
			txCount, ids := 0, 0
			withTx := func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
				txCount++
				if err := fn(ctx, f); err != nil {
					return err
				}

				if phase == "preflight commit" && txCount == 1 || phase == "creation commit" && txCount == 2 {
					return cause
				}

				return nil
			}
			if phase == "insert" {
				f.insert = func(*account.Account) (*account.Account, error) { return nil, cause }
			}
			if phase == "complete" {
				f.completeErr = cause
			}

			s, err := New(
				withTx,
				func(context.Context) (ident.AccountID, error) {
					ids++
					return 21, nil
				},
				func() time.Time { return instant },
				func(context.Context, ident.OwnerID) (int64, error) { return 7, nil },
			)
			if err != nil {
				t.Fatal(err)
			}

			result, err := s.Execute(context.Background(), input())
			if phase != "success" {
				if !errors.Is(err, cause) || result != (command.Result{}) {
					t.Fatalf("failure exposed success: %+v %v", result, err)
				}

				if phase == "preflight commit" && ids != 0 {
					t.Fatal("allocated after failed preflight")
				}

				return
			}

			if err != nil ||
				result.ID != "21" ||
				result.Status != "ACTIVE" ||
				result.DisplayName != input().DisplayName ||
				!result.CreatedAt.Equal(instant) ||
				ids != 1 ||
				txCount != 2 {
				t.Fatalf("unexpected result %+v %v", result, err)
			}

			if strings.Join(f.calls, ",") != "authority,lookup,authority,claim,insert,complete" {
				t.Fatal(f.calls)
			}
		})
	}
}

func TestReplayCurrentGuardBeforeConflict(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status lifecycle.Status
		gen    int64
		fp     string
		want   error
	}{
		{"active", lifecycle.Active, 0, fingerprint("BINANCE", input().DisplayName), nil},
		{"archived", lifecycle.Archived, 0, fingerprint("BINANCE", input().DisplayName), nil},
		{"conflict", lifecycle.Active, 0, strings.Repeat("a", 64), command.ErrConflict},
		{"deleting", lifecycle.DeletionPending, 1, fingerprint("BINANCE", input().DisplayName), command.ErrDeleted},
		{"deleted changed input", lifecycle.DeletionFailed, 2, strings.Repeat("a", 64), command.ErrDeleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeStore{
				lookup: port.AccountCreationClaim{AccountID: 21, Fingerprint: tc.fp},
				loaded: restored(t, tc.status, tc.gen),
			}
			checks := 0
			s, _ := New(func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
				return fn(ctx, f)
			},
				func(context.Context) (ident.AccountID, error) {
					t.Fatal("replay allocated")
					return 0, nil
				}, func() time.Time {
					t.Fatal("replay clock")
					return time.Time{}
				},
				func(context.Context, ident.OwnerID) (int64, error) {
					checks++
					return 7, nil
				})
			got, err := s.Execute(context.Background(), input())
			if !errors.Is(err, tc.want) || checks != 1 {
				t.Fatalf("unexpected replay %v", err)
			}
			if tc.want == nil {
				if got.ID != "21" || got.DisplayName != "current metadata" || got.Status != string(tc.status) {
					t.Fatal(got)
				}
			} else if got != (command.Result{}) {
				t.Fatal("success on failure")
			}

			if strings.Join(f.calls, ",") != "authority,lookup,load" {
				t.Fatal(f.calls)
			}
		})
	}
}

func TestReplayWinsCreationRace(t *testing.T) {
	f := &fakeStore{
		lookup: port.AccountCreationClaim{New: true},
		claim:  port.AccountCreationClaim{AccountID: 21, Fingerprint: fingerprint("BINANCE", input().DisplayName)},
		loaded: restored(t, lifecycle.Active, 0),
	}
	ids := 0
	s, _ := New(func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
		return fn(ctx, f)
	},
		func(context.Context) (ident.AccountID, error) {
			ids++
			return 22, nil
		}, func() time.Time { return instant }, func(context.Context, ident.OwnerID) (int64, error) { return 7, nil })
	got, err := s.Execute(context.Background(), input())
	if err != nil || got.ID != "21" || ids != 1 || strings.Join(f.calls, ",") != "authority,lookup,authority,claim,load" {
		t.Fatalf("race result %+v %v %v", got, err, f.calls)
	}
}

func TestInvalidInputAndAuthorityFailBeforeIDOrDB(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*command.Command)
	}{
		{"owner", func(c *command.Command) { c.OwnerID = "011" }},
		{"venue", func(c *command.Command) { c.Venue = "binance" }},
		{"key", func(c *command.Command) { c.Key = "bad key" }},
		{"empty name", func(c *command.Command) { c.DisplayName = "" }},
		{"nul name", func(c *command.Command) { c.DisplayName = "a\x00" }},
		{"invalid utf8", func(c *command.Command) { c.DisplayName = string([]byte{0xff}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := New(func(context.Context, func(context.Context, port.AccountCreationStore) error) error {
				t.Fatal("DB called")
				return nil
			},
				func(context.Context) (ident.AccountID, error) {
					t.Fatal("ID called")
					return 0, nil
				}, func() time.Time { return instant }, func(context.Context, ident.OwnerID) (int64, error) {
					t.Fatal("authority called")
					return 0, nil
				})
			c := input()
			tc.change(&c)
			r, err := s.Execute(context.Background(), c)
			if !errors.Is(err, command.ErrInvalidArgument) || r != (command.Result{}) {
				t.Fatal(r, err)
			}
		})
	}

	denied := errors.New("authority denied")
	s, _ := New(func(context.Context, func(context.Context, port.AccountCreationStore) error) error {
		t.Fatal("DB called")
		return nil
	},
		func(context.Context) (ident.AccountID, error) {
			t.Fatal("ID called")
			return 0, nil
		}, func() time.Time { return instant }, func(context.Context, ident.OwnerID) (int64, error) { return 0, denied })
	if r, err := s.Execute(context.Background(), input()); !errors.Is(err, denied) || r != (command.Result{}) {
		t.Fatal(r, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Execute(ctx, input()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	if _, err := New(nil, nil, nil, nil); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal(err)
	}

	var zero Service
	if _, err := zero.Execute(context.Background(), input()); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestUnknownAndInvalidStoredResultsNeverBecomeSuccess(t *testing.T) {
	f := &fakeStore{lookup: port.AccountCreationClaim{AccountID: 0}}
	withTx := func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
		return fn(ctx, f)
	}
	s, _ := New(
		withTx,
		func(context.Context) (ident.AccountID, error) { return 22, nil },
		func() time.Time { return instant },
		func(context.Context, ident.OwnerID) (int64, error) { return 7, nil },
	)
	if r, err := s.Execute(context.Background(), input()); !errors.Is(err, command.ErrIntegrity) ||
		r != (command.Result{}) {
		t.Fatal(r, err)
	}

	f.lookup = port.AccountCreationClaim{New: true}
	f.claim = port.AccountCreationClaim{New: true}
	s.withTx = func(ctx context.Context, fn func(context.Context, port.AccountCreationStore) error) error {
		if err := fn(ctx, f); err != nil {
			return err
		}

		if len(f.calls) > 2 {
			return command.ErrOutcomeUnknown
		}

		return nil
	}
	f.calls = nil
	if r, err := s.Execute(context.Background(), input()); !errors.Is(err, command.ErrOutcomeUnknown) ||
		r != (command.Result{}) {
		t.Fatal(r, err)
	}
}
