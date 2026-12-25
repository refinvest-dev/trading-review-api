package account_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/accountstate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/ident"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/lifecycle"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type listReader struct {
	read func(context.Context, ident.OwnerID, int64, int32) (port.AccountListSnapshot, error)
}

func (r listReader) ListAccounts(ctx context.Context, o ident.OwnerID, offset int64, size int32) (port.AccountListSnapshot, error) {
	return r.read(ctx, o, offset, size)
}

func listItem(id int64) port.AccountListItem {
	return port.AccountListItem{
		Scope: accountstate.Scope{
			ID:     ident.AccountID(id),
			Owner:  7,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		},
		View: query.Account{
			ID:          strconv.FormatInt(id, 10),
			Venue:       "BINANCE",
			DisplayName: "원문",
			Status:      "ACTIVE",
			CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC),
		},
	}
}

func listRequest() query.ListAccountsQuery {
	return query.ListAccountsQuery{
		OwnerID: "7",
		Page:    0,
		Size:    20,
	}
}

func TestListAccountsRejectsInputsBeforeAuthorityAndTx(t *testing.T) {
	for _, mode := range []string{
		"empty owner",
		"zero owner",
		"negative owner",
		"leading zero",
		"plus owner",
		"owner overflow",
		"negative page",
		"zero size",
		"large size",
		"offset overflow",
	} {
		t.Run(mode, func(t *testing.T) {
			request := listRequest()

			switch mode {
			case "empty owner":
				request.OwnerID = ""
			case "zero owner":
				request.OwnerID = "0"
			case "negative owner":
				request.OwnerID = "-1"
			case "leading zero":
				request.OwnerID = "07"
			case "plus owner":
				request.OwnerID = "+7"
			case "owner overflow":
				request.OwnerID = "9223372036854775808"
			case "negative page":
				request.Page = -1
			case "zero size":
				request.Size = 0
			case "large size":
				request.Size = 101
			case "offset overflow":
				request.Page = math.MaxInt64
				request.Size = 100
			}

			s, _ := app.NewLister(func(context.Context, func(context.Context, port.AccountListReader) error) error {
				t.Fatal("invalid input reached Tx")
				return nil
			}, func(context.Context, ident.OwnerID) error {
				t.Fatal("invalid input reached authority")
				return nil
			})
			result, err := s.Execute(context.Background(), request)
			if !errors.Is(err, query.ErrInvalidArgument) || !reflect.DeepEqual(result, query.AccountPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListAccountsPaginationAndAuthority(t *testing.T) {
	for _, tc := range []struct {
		name  string
		page  int64
		size  int32
		total int64
		items []port.AccountListItem
	}{
		{"first", 0, 1, 2, []port.AccountListItem{listItem(9)}},
		{"last", 1, 1, 2, []port.AccountListItem{listItem(8)}},
		{"empty", 0, 100, 0, nil},
		{"out of range", 2, 1, 2, nil},
		{"maximum offset", math.MaxInt64, 1, 2, nil},
		{"safe multiplication", math.MaxInt64 / 100, 100, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			reader := listReader{
				func(_ context.Context, owner ident.OwnerID, offset int64, size int32) (port.AccountListSnapshot, error) {
					if owner != 7 || offset != tc.page*int64(tc.size) || size != tc.size || calls != 1 {
						t.Fatal("wrong read inputs/authority ordering")
					}

					return port.AccountListSnapshot{Items: tc.items, Total: tc.total}, nil
				},
			}
			s, _ := app.NewLister(func(ctx context.Context, fn func(context.Context, port.AccountListReader) error) error {
				return fn(ctx, reader)
			}, func(context.Context, ident.OwnerID) error {
				calls++
				return nil
			})

			for range 2 {
				calls = 0
				result, err := s.Execute(context.Background(), query.ListAccountsQuery{
					OwnerID: "7",
					Page:    tc.page,
					Size:    tc.size,
				})
				if err != nil ||
					result.Items == nil ||
					result.Page != tc.page ||
					result.Size != tc.size ||
					result.Total != tc.total ||
					len(result.Items) != len(tc.items) {
					t.Fatal(result, err)
				}
			}
		})
	}
}

func TestListAccountsRejectsCorruptProjection(t *testing.T) {
	for _, mode := range []string{
		"negative total",
		"missing item",
		"excess item",
		"owner",
		"scope id",
		"view id",
		"view venue",
		"view status",
		"archived generation",
		"deleted",
		"empty name",
		"zero time",
		"future time",
		"duplicate",
		"duplicate different dates",
		"reversed ids",
		"reversed dates",
	} {
		t.Run(mode, func(t *testing.T) {
			snapshot := port.AccountListSnapshot{Items: []port.AccountListItem{listItem(9)}, Total: 1}
			item := &snapshot.Items[0]

			switch mode {
			case "negative total":
				snapshot.Total = -1
			case "missing item":
				snapshot.Items = nil
			case "excess item":
				snapshot.Total = 0
			case "owner":
				item.Scope.Owner = 8
			case "scope id":
				item.Scope.ID = 0
			case "view id":
				item.View.ID = "09"
			case "view venue":
				item.View.Venue = "other"
			case "view status":
				item.View.Status = "ARCHIVED"
			case "archived generation":
				item.Scope.Status = lifecycle.Archived
				item.View.Status = "ARCHIVED"
				item.Scope.Generation = 1
			case "deleted":
				item.Scope.Status = lifecycle.DeletionPending
				item.View.Status = "DELETION_PENDING"
				item.Scope.Generation = 1
			case "empty name":
				item.View.DisplayName = ""
			case "zero time":
				item.View.CreatedAt = time.Time{}
			case "future time":
				item.View.CreatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
			case "duplicate":
				snapshot.Items = append(snapshot.Items, listItem(9))
				snapshot.Total = 2
			case "duplicate different dates":
				second := listItem(9)
				second.View.CreatedAt = second.View.CreatedAt.Add(-time.Hour)
				snapshot.Items = append(snapshot.Items, second)
				snapshot.Total = 2
			case "reversed ids":
				snapshot.Items = append(snapshot.Items, listItem(10))
				snapshot.Total = 2
			case "reversed dates":
				second := listItem(8)
				second.View.CreatedAt = second.View.CreatedAt.Add(time.Hour)
				snapshot.Items = append(snapshot.Items, second)
				snapshot.Total = 2
			}

			s, _ := app.NewLister(func(ctx context.Context, fn func(context.Context, port.AccountListReader) error) error {
				return fn(ctx, listReader{
					func(context.Context, ident.OwnerID, int64, int32) (port.AccountListSnapshot, error) {
						return snapshot, nil
					},
				})
			}, func(context.Context, ident.OwnerID) error { return nil })
			result, err := s.Execute(context.Background(), listRequest())
			if !errors.Is(err, query.ErrUnavailable) || !reflect.DeepEqual(result, query.AccountPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListAccountsFailureNeverReturnsPartialSuccess(t *testing.T) {
	marker := errors.New("original failure")

	for _, mode := range []string{
		"authority",
		"authority cancels",
		"reader",
		"commit",
		"unknown commit",
		"nil reader",
		"nil service",
		"cancelled",
		"nil run",
		"nil authority",
	} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			reader := listReader{
				func(context.Context, ident.OwnerID, int64, int32) (port.AccountListSnapshot, error) {
					if mode == "reader" {
						return port.AccountListSnapshot{Items: []port.AccountListItem{listItem(9)}, Total: 1}, marker
					}

					return port.AccountListSnapshot{}, nil
				},
			}
			run := port.AccountListTx(func(ctx context.Context, fn func(context.Context, port.AccountListReader) error) error {
				if mode == "authority" || mode == "authority cancels" || mode == "cancelled" {
					t.Fatal("rejected authority/cancel reached Tx")
				}
				if mode == "nil reader" {
					return fn(ctx, nil)
				}

				if err := fn(ctx, reader); err != nil {
					return err
				}

				if mode == "commit" || mode == "unknown commit" {
					return marker
				}

				return nil
			})
			authorize := func(context.Context, ident.OwnerID) error {
				if mode == "authority" {
					return marker
				}
				if mode == "authority cancels" {
					cancel()
				}

				return nil
			}
			if mode == "nil run" {
				run = nil
			}
			if mode == "nil authority" {
				authorize = nil
			}

			s, constructErr := app.NewLister(run, authorize)
			if mode == "nil run" || mode == "nil authority" {
				if !errors.Is(constructErr, query.ErrUnavailable) {
					t.Fatal(constructErr)
				}

				return
			}
			if mode == "nil service" {
				s = nil
			}
			if mode == "cancelled" {
				cancel()
			}

			result, err := s.Execute(ctx, listRequest())
			if err == nil || !reflect.DeepEqual(result, query.AccountPage{}) {
				t.Fatal("partial success", result, err)
			}

			if mode == "authority" || mode == "reader" || mode == "commit" || mode == "unknown commit" {
				if !errors.Is(err, marker) {
					t.Fatal("cause lost", err)
				}
			}
			if mode == "cancelled" || mode == "authority cancels" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestListAccountsReadsTheRequestedPage(t *testing.T) {
	newest := listItem(7)
	newest.View.CreatedAt = newest.View.CreatedAt.Add(time.Hour)

	for _, tc := range []struct {
		name  string
		page  int64
		size  int32
		total int64
		items []port.AccountListItem
	}{
		{"full page", 0, 3, 4, []port.AccountListItem{newest, listItem(9), listItem(8)}},
		{"partial last page", 1, 3, 4, []port.AccountListItem{listItem(6)}},
		{"after the last page", 3, 1, 2, nil},
		{"negative total", 0, 20, -1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			reader := listReader{
				func(_ context.Context, owner ident.OwnerID, offset int64, size int32) (port.AccountListSnapshot, error) {
					calls = append(calls, "read")
					if owner != 7 || offset != tc.page*int64(tc.size) || size != tc.size {
						t.Fatal("wrong read inputs", owner, offset, size)
					}
					return port.AccountListSnapshot{Items: tc.items, Total: tc.total}, nil
				},
			}
			s, err := app.NewLister(
				func(ctx context.Context, fn func(context.Context, port.AccountListReader) error) error {
					calls = append(calls, "begin")
					return fn(ctx, reader)
				},
				func(_ context.Context, owner ident.OwnerID) error {
					calls = append(calls, "authorize")
					if owner != 7 {
						t.Fatal("wrong authorized owner", owner)
					}
					return nil
				},
			)
			if err != nil {
				t.Fatal(err)
			}

			var wantErr error
			want := query.AccountPage{Items: []query.Account{}, Page: tc.page, Size: tc.size, Total: tc.total}
			for _, item := range tc.items {
				want.Items = append(want.Items, item.View)
			}
			if tc.total < 0 {
				want, wantErr = query.AccountPage{}, query.ErrUnavailable
			}

			result, err := s.Execute(context.Background(), query.ListAccountsQuery{OwnerID: "7", Page: tc.page, Size: tc.size})
			if !errors.Is(err, wantErr) || !reflect.DeepEqual(result, want) {
				t.Fatal(result, err)
			}
			if !reflect.DeepEqual(calls, []string{"authorize", "begin", "read"}) {
				t.Fatal(calls)
			}
		})
	}
}
