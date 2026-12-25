package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/book/internal/port"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
)

var instant = time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)

func input() command.Command {
	return command.Command{
		OwnerID:         "11",
		AccountID:       "9007199254740993",
		DisplayName:     "한글 book",
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
		ReviewTimezone:  "Asia/Seoul",
		Key:             "request-1",
	}
}

type fakeStore struct {
	lookup, claim       port.BookCreationClaim
	parent              domain.AccountParent
	existing            bookstate.Snapshot
	parentErr, writeErr error
	authorityErr        error
	calls               []string
}

func (f *fakeStore) LockOwnerAuthority(_ context.Context, owner ident.OwnerID, revision int64) error {
	f.calls = append(f.calls, "authority")
	if owner != 11 || revision != 7 {
		return command.ErrAuthorityUnavailable
	}
	return f.authorityErr
}

func (f *fakeStore) Lookup(context.Context, ident.OwnerID, string) (port.BookCreationClaim, error) {
	f.calls = append(f.calls, "lookup")
	return f.lookup, nil
}

func (f *fakeStore) Claim(context.Context, ident.OwnerID, string, string) (port.BookCreationClaim, error) {
	f.calls = append(f.calls, "claim")
	return f.claim, nil
}

func (f *fakeStore) LoadParentByID(context.Context, ident.OwnerID, ident.AccountID) (domain.AccountParent, error) {
	f.calls = append(f.calls, "parent")
	return f.parent, f.parentErr
}

func (f *fakeStore) LoadReplayByID(context.Context, ident.OwnerID, ident.BookID) (bookstate.Snapshot, error) {
	f.calls = append(f.calls, "book")
	return f.existing, nil
}

func (f *fakeStore) Insert(_ context.Context, b *domain.Book) (*domain.Book, error) {
	f.calls = append(f.calls, "insert")
	return b, nil
}

func (f *fakeStore) Complete(context.Context, ident.OwnerID, string, ident.BookID) error {
	f.calls = append(f.calls, "complete")
	return f.writeErr
}

func fixture(t *testing.T) *fakeStore {
	t.Helper()
	parent := domain.AccountParent{
		ID:     9007199254740993,
		Owner:  11,
		Venue:  "BINANCE",
		Status: lifecycle.Active,
	}

	existing, err := domain.New(
		parent,
		domain.NewParams{
			ID:              21,
			DisplayName:     input().DisplayName,
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
			ReviewTimezone:  "Asia/Seoul",
		},
		instant,
	)
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := existing.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	return &fakeStore{
		lookup:   port.BookCreationClaim{New: true},
		claim:    port.BookCreationClaim{New: true},
		parent:   parent,
		existing: snapshot,
	}
}

func service(t *testing.T, f *fakeStore) (*Service, *int) {
	t.Helper()
	ids := 0
	s, err := New(func(ctx context.Context, fn func(context.Context, port.BookCreationStore) error) error {
		return fn(ctx, f)
	},
		func(context.Context) (ident.BookID, error) {
			ids++
			return 22, nil
		}, func() time.Time { return instant }, func(context.Context, ident.OwnerID) (int64, error) { return 7, nil })
	if err != nil {
		t.Fatal(err)
	}

	return s, &ids
}

func TestBookIdentityAndKeyCompatibility(t *testing.T) {
	original := input()
	if got := fingerprint(original); got != "e28915c2d7f4e675f0f24e13607f3c219ad4fa6be58aa1485643bbde9c4e1308" {
		t.Fatal(got)
	}

	for _, change := range []func(*command.Command){
		func(c *command.Command) { c.AccountID = "9007199254740994" },
		func(c *command.Command) { c.DisplayName = " 한글 book" },
		func(c *command.Command) { c.ReviewTimezone = "UTC" },
	} {
		changed := original
		change(&changed)
		if fingerprint(changed) == fingerprint(original) {
			t.Fatal("binding collapsed")
		}
	}

	for _, key := range []string{"A._~-9", strings.Repeat("a", 128)} {
		if !validKey(key) {
			t.Fatal("valid key rejected")
		}
	}

	for _, key := range []string{"", "bad key", "한글", strings.Repeat("a", 129), "a/"} {
		if validKey(key) {
			t.Fatal("invalid key accepted")
		}
	}
}

func TestBookCreationSequenceAndCommitResult(t *testing.T) {
	for _, mode := range []string{"success", "complete failure", "preflight commit", "final unknown"} {
		t.Run(mode, func(t *testing.T) {
			f := fixture(t)
			s, ids := service(t, f)
			cause := errors.New("synthetic failure")
			if mode == "complete failure" {
				f.writeErr = cause
			}

			calls := 0
			original := s.withTx
			s.withTx = func(ctx context.Context, fn func(context.Context, port.BookCreationStore) error) error {
				calls++
				if err := original(ctx, fn); err != nil {
					return err
				}

				if mode == "preflight commit" && calls == 1 {
					return cause
				}
				if mode == "final unknown" && calls == 2 {
					return command.ErrOutcomeUnknown
				}

				return nil
			}
			result, err := s.Execute(context.Background(), input())
			if mode != "success" {
				want := cause
				if mode == "final unknown" {
					want = command.ErrOutcomeUnknown
				}

				if !errors.Is(err, want) || result != (command.Result{}) {
					t.Fatal(result, err)
				}

				if mode == "preflight commit" && *ids != 0 {
					t.Fatal("allocation after failed preflight")
				}

				return
			}

			if err != nil ||
				result.ID != "22" ||
				result.AccountID != input().AccountID ||
				result.Status != "ACTIVE" ||
				!result.CreatedAt.Equal(instant) ||
				*ids != 1 {
				t.Fatal(result, err)
			}

			if strings.Join(f.calls, ",") != "authority,lookup,parent,authority,claim,parent,insert,complete" {
				t.Fatal(f.calls)
			}
		})
	}
}

func TestBookReplayRevalidatesParentAndBook(t *testing.T) {
	for _, mode := range []string{
		"active",
		"archived parent",
		"deleted parent",
		"unsupported changed zone",
		"legacy exact zone",
		"invalid fingerprint",
		"archived book",
		"deleted book",
		"wrong parent",
		"wrong zone",
		"conflict",
		"null mapping",
		"parent before conflict",
	} {
		t.Run(mode, func(t *testing.T) {
			f := fixture(t)
			s, ids := service(t, f)
			f.lookup = port.BookCreationClaim{BookID: 21, Fingerprint: fingerprint(input())}
			want := error(nil)
			cmd := input()

			switch mode {
			case "archived parent", "deleted parent", "parent before conflict":
				f.parent.Status = lifecycle.Archived
				if mode == "deleted parent" {
					f.parent.Status = lifecycle.DeletionPending
				}

				want = command.ErrDeleted
				if mode == "parent before conflict" {
					cmd.DisplayName = "different"
				}
			case "unsupported changed zone":
				cmd.ReviewTimezone = "SystemV/EST5"
				want = command.ErrConflict
			case "legacy exact zone":
				cmd.ReviewTimezone = "SystemV/EST5"
				f.existing.ReviewTimezone = cmd.ReviewTimezone
				f.lookup.Fingerprint = fingerprint(cmd)
			case "invalid fingerprint":
				f.lookup.Fingerprint = strings.Repeat("X", 64)
				want = command.ErrIntegrity
			case "archived book", "deleted book", "wrong parent", "wrong zone":
				state := f.existing
				if mode == "wrong zone" {
					state.ReviewTimezone = "UTC"
					want = command.ErrIntegrity
				} else if mode == "wrong parent" {
					state.AccountID++
					want = command.ErrIntegrity
				} else {
					state.Status = lifecycle.Archived
					want = command.ErrDeleted
				}
				if mode == "deleted book" {
					state.Status = lifecycle.DeletionFailed
					state.DeletionGeneration = 2
				}

				f.existing = state
			case "conflict":
				cmd.DisplayName = "different"
				want = command.ErrConflict
			case "null mapping":
				f.lookup.BookID = 0
				want = command.ErrIntegrity
			}

			result, err := s.Execute(context.Background(), cmd)
			if !errors.Is(err, want) || *ids != 0 {
				t.Fatal(result, err)
			}
			if want == nil {
				if result.ID != "21" {
					t.Fatal(result)
				}
			} else if result != (command.Result{}) {
				t.Fatal("failure exposed success")
			}

			if strings.Contains(strings.Join(f.calls, ","), "claim") {
				t.Fatal("replay claimed again")
			}
		})
	}
}

func TestBookRaceLoserUsesOriginalIdentity(t *testing.T) {
	f := fixture(t)
	s, ids := service(t, f)
	f.claim = port.BookCreationClaim{BookID: 21, Fingerprint: fingerprint(input())}
	result, err := s.Execute(context.Background(), input())
	if err != nil ||
		result.ID != "21" ||
		*ids != 1 ||
		strings.Join(f.calls, ",") != "authority,lookup,parent,authority,claim,parent,book" {
		t.Fatal(result, err, f.calls)
	}
}

func TestBookInvalidInputAndAuthorityFailBeforeWork(t *testing.T) {
	for _, change := range []func(*command.Command){
		func(c *command.Command) { c.OwnerID = "011" },
		func(c *command.Command) { c.AccountID = "0" },
		func(c *command.Command) { c.Key = "bad key" },
		func(c *command.Command) { c.DisplayName = "" },
		func(c *command.Command) { c.PositionMode = "HEDGE" },
		func(c *command.Command) { c.SettlementAsset = "BTC" },
		func(c *command.Command) { c.ReviewTimezone = "   " },
		func(c *command.Command) { c.ReviewTimezone = "UTC\x00" },
	} {
		f := fixture(t)
		s, ids := service(t, f)
		cmd := input()
		change(&cmd)
		s.authorize = func(context.Context, ident.OwnerID) (int64, error) {
			t.Fatal("invalid input reached authority")
			return 0, nil
		}
		if r, err := s.Execute(context.Background(), cmd); !errors.Is(err, command.ErrInvalidArgument) ||
			r != (command.Result{}) ||
			*ids != 0 ||
			len(f.calls) != 0 {
			t.Fatal(r, err)
		}
	}

	f := fixture(t)
	s, ids := service(t, f)
	denied := errors.New("authority denied")
	s.authorize = func(context.Context, ident.OwnerID) (int64, error) { return 0, denied }
	if r, err := s.Execute(context.Background(), input()); !errors.Is(err, denied) ||
		r != (command.Result{}) ||
		*ids != 0 ||
		len(f.calls) != 0 {
		t.Fatal(r, err)
	}

	s.authorize = func(context.Context, ident.OwnerID) (int64, error) { return 0, nil }
	if got, err := s.Execute(context.Background(), input()); !errors.Is(err, command.ErrAuthorityUnavailable) ||
		got != (command.Result{}) || len(f.calls) != 0 || *ids != 0 {
		t.Fatal("missing authority revision reached the Store", err)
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

// failingStore fails one step that fakeStore always lets through.
type failingStore struct {
	*fakeStore
	lookupErr error
	// refuseLock is the number of the authority lock that fails; zero fails none.
	refuseLock int
	locks      int
}

func (f *failingStore) LockOwnerAuthority(ctx context.Context, owner ident.OwnerID, revision int64) error {
	f.locks++
	if err := f.fakeStore.LockOwnerAuthority(ctx, owner, revision); err != nil {
		return err
	}
	if f.locks == f.refuseLock {
		return command.ErrAuthorityUnavailable
	}

	return nil
}

func (f *failingStore) Lookup(ctx context.Context, owner ident.OwnerID, key string) (port.BookCreationClaim, error) {
	claim, err := f.fakeStore.Lookup(ctx, owner, key)
	if f.lookupErr != nil {
		return port.BookCreationClaim{}, f.lookupErr
	}

	return claim, err
}

func TestBookCreationStopsAtFailedStep(t *testing.T) {
	cause := errors.New("synthetic failure")

	for _, test := range []struct {
		name   string
		change func(*Service, *failingStore, *command.Command, context.CancelFunc)
		want   error
		calls  string
		ids    int
	}{
		{
			name: "canceled during authority",
			change: func(s *Service, _ *failingStore, _ *command.Command, cancel context.CancelFunc) {
				s.authorize = func(context.Context, ident.OwnerID) (int64, error) {
					cancel()
					return 7, nil
				}
			},
			want: context.Canceled,
		},
		{
			name: "authority lock before lookup",
			change: func(_ *Service, f *failingStore, _ *command.Command, _ context.CancelFunc) {
				f.refuseLock = 1
			},
			want:  command.ErrAuthorityUnavailable,
			calls: "authority",
		},
		{
			name: "lookup",
			change: func(_ *Service, f *failingStore, _ *command.Command, _ context.CancelFunc) {
				f.lookupErr = cause
			},
			want:  cause,
			calls: "authority,lookup",
		},
		{
			name: "unsupported timezone of a new key",
			change: func(_ *Service, _ *failingStore, cmd *command.Command, _ context.CancelFunc) {
				cmd.ReviewTimezone = "SystemV/EST5"
			},
			want:  command.ErrInvalidTimezone,
			calls: "authority,lookup,parent",
		},
		{
			name: "ID allocation",
			change: func(s *Service, _ *failingStore, _ *command.Command, _ context.CancelFunc) {
				s.nextID = func(context.Context) (ident.BookID, error) { return 0, cause }
			},
			want:  cause,
			calls: "authority,lookup,parent",
		},
		{
			name: "invalid allocated ID",
			change: func(s *Service, _ *failingStore, _ *command.Command, _ context.CancelFunc) {
				s.nextID = func(context.Context) (ident.BookID, error) { return 0, nil }
			},
			want:  command.ErrIntegrity,
			calls: "authority,lookup,parent",
		},
		{
			name: "authority lock before claim",
			change: func(_ *Service, f *failingStore, _ *command.Command, _ context.CancelFunc) {
				f.refuseLock = 2
			},
			want:  command.ErrAuthorityUnavailable,
			calls: "authority,lookup,parent,authority",
			ids:   1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			f := &failingStore{fakeStore: fixture(t)}
			s, ids := service(t, f.fakeStore)
			s.withTx = func(ctx context.Context, fn func(context.Context, port.BookCreationStore) error) error {
				return fn(ctx, f)
			}
			cmd := input()
			test.change(s, f, &cmd, cancel)

			result, err := s.Execute(ctx, cmd)
			if !errors.Is(err, test.want) || result != (command.Result{}) {
				t.Fatal(result, err)
			}
			if got := strings.Join(f.calls, ","); got != test.calls || *ids != test.ids {
				t.Fatal(got, *ids)
			}
		})
	}
}
