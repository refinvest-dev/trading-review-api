package book_test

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
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/port"
)

type bookListReader struct {
	read func(context.Context, ident.OwnerID, ident.AccountID, int64, int32) (port.BookListSnapshot, error)
}

func (r bookListReader) ListBooks(
	ctx context.Context,
	owner ident.OwnerID,
	parent ident.AccountID,
	offset int64,
	size int32,
) (port.BookListSnapshot, error) {
	return r.read(ctx, owner, parent, offset, size)
}

func bookListItem(id int64) port.BookListItem {
	return port.BookListItem{
		Scope: domain.BookScope{
			ID:              ident.BookID(id),
			AccountID:       11,
			Owner:           7,
			Venue:           "BINANCE",
			Status:          lifecycle.Active,
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
		},
		View: query.Book{
			ID:              strconv.FormatInt(id, 10),
			AccountID:       "11",
			Venue:           "BINANCE",
			DisplayName:     "원문 book",
			ProductFamily:   "LINEAR_PERPETUAL",
			PositionMode:    "ONE_WAY",
			SettlementAsset: "USDT",
			ReviewTimezone:  "Asia/Seoul",
			Status:          "ACTIVE",
			CreatedAt:       time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC),
		},
	}
}

func bookListSnapshot() port.BookListSnapshot {
	return port.BookListSnapshot{
		ParentFound: true,
		Parent: accountstate.Scope{
			ID:     11,
			Owner:  7,
			Venue:  "BINANCE",
			Status: lifecycle.Active,
		},
		Items: []port.BookListItem{bookListItem(19)},
		Total: 1,
	}
}

func bookListRequest() query.ListBooksQuery {
	return query.ListBooksQuery{
		OwnerID:   "7",
		AccountID: "11",
		Size:      20,
	}
}

func bookListService(t *testing.T, snapshot port.BookListSnapshot) *app.Lister {
	t.Helper()

	s, err := app.NewLister(
		func(ctx context.Context, fn func(context.Context, port.BookListReader) error) error {
			reader := bookListReader{
				read: func(context.Context, ident.OwnerID, ident.AccountID, int64, int32) (port.BookListSnapshot, error) {
					return snapshot, nil
				},
			}
			return fn(ctx, reader)
		},
		func(context.Context, ident.OwnerID) error { return nil },
	)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestListBooksRejectsInvalidInputBeforeAuthority(t *testing.T) {
	cases := []string{
		"owner", "parent empty", "parent zero", "parent leading zero", "parent plus", "parent overflow",
		"negative page", "zero size", "large size", "offset overflow",
	}

	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			request := bookListRequest()

			switch mode {
			case "owner":
				request.OwnerID = "07"
			case "parent empty":
				request.AccountID = ""
			case "parent zero":
				request.AccountID = "0"
			case "parent leading zero":
				request.AccountID = "011"
			case "parent plus":
				request.AccountID = "+11"
			case "parent overflow":
				request.AccountID = "9223372036854775808"
			case "negative page":
				request.Page = -1
			case "zero size":
				request.Size = 0
			case "large size":
				request.Size = 101
			case "offset overflow":
				request.Page, request.Size = math.MaxInt64, 100
			}

			s, _ := app.NewLister(
				func(context.Context, func(context.Context, port.BookListReader) error) error {
					t.Fatal("invalid input reached Tx")
					return nil
				},
				func(context.Context, ident.OwnerID) error {
					t.Fatal("invalid input reached authority")
					return nil
				},
			)

			result, err := s.Execute(context.Background(), request)
			if !errors.Is(err, query.ErrInvalidArgument) || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListBooksParentGuardPrecedesPageValidation(t *testing.T) {
	cases := []struct {
		name string
		want error
	}{
		{"absent", query.ErrNotFound},
		{"foreign", query.ErrNotFound},
		{"tombstone", query.ErrDeleted},
		{"purged proof", query.ErrDeleted},
		{"pending", query.ErrDeleted},
		{"failed", query.ErrDeleted},
		{"wrong id", query.ErrUnavailable},
		{"invalid generation", query.ErrUnavailable},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := bookListSnapshot()
			snapshot.Total = -1 // Guard errors must not be replaced by item/count failures.
			switch tc.name {
			case "absent":
				snapshot.ParentFound = false
			case "foreign":
				snapshot.Parent.Owner = 8
			case "tombstone":
				snapshot.ParentDeleted = true
			case "purged proof":
				snapshot.ParentFound, snapshot.ParentDeleted = false, true
			case "pending":
				snapshot.Parent.Status, snapshot.Parent.Generation = lifecycle.DeletionPending, 1
			case "failed":
				snapshot.Parent.Status, snapshot.Parent.Generation = lifecycle.DeletionFailed, 1
			case "wrong id":
				snapshot.Parent.ID = 12
			case "invalid generation":
				snapshot.Parent.Status, snapshot.Parent.Generation = lifecycle.Archived, 1
			}

			result, err := bookListService(t, snapshot).Execute(context.Background(), bookListRequest())
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListBooksArchivedMetadataAndEmptyPages(t *testing.T) {
	for _, mode := range []string{"active", "archived parent", "archived book", "both archived", "empty", "maximum offset"} {
		t.Run(mode, func(t *testing.T) {
			snapshot := bookListSnapshot()
			request := bookListRequest()

			switch mode {
			case "archived parent":
				snapshot.Parent.Status = lifecycle.Archived
			case "archived book":
				snapshot.Items[0].Scope.Status = lifecycle.Archived
				snapshot.Items[0].View.Status = "ARCHIVED"
			case "both archived":
				snapshot.Parent.Status = lifecycle.Archived
				snapshot.Items[0].Scope.Status = lifecycle.Archived
				snapshot.Items[0].View.Status = "ARCHIVED"
			case "empty":
				snapshot.Items, snapshot.Total = nil, 0
				request.Size = 100
			case "maximum offset":
				snapshot.Items = nil
				request.Page, request.Size = math.MaxInt64, 1
			}

			result, err := bookListService(t, snapshot).Execute(context.Background(), request)
			if err != nil ||
				result.Items == nil ||
				result.Total != snapshot.Total ||
				result.Page != request.Page ||
				result.Size != request.Size ||
				len(result.Items) != len(snapshot.Items) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListBooksRejectsCorruptPage(t *testing.T) {
	modes := []string{
		"negative total", "missing item", "excess item", "owner", "parent", "view parent", "view id",
		"view venue", "view status", "view product", "view mode", "view asset", "scope product",
		"deleted", "generation", "empty name", "empty zone", "zero time", "time range",
		"duplicate", "duplicate different dates", "reversed ids", "reversed dates",
	}

	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			snapshot := bookListSnapshot()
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
			case "parent":
				item.Scope.AccountID = 12
			case "view parent":
				item.View.AccountID = "12"
			case "view id":
				item.View.ID = "019"
			case "view venue":
				item.View.Venue = "other"
			case "view status":
				item.View.Status = "ARCHIVED"
			case "view product":
				item.View.ProductFamily = "SPOT"
			case "view mode":
				item.View.PositionMode = "HEDGE"
			case "view asset":
				item.View.SettlementAsset = "BTC"
			case "scope product":
				item.Scope.ProductFamily = "SPOT"
			case "deleted":
				item.Scope.Status, item.Scope.Generation = lifecycle.DeletionPending, 1
			case "generation":
				item.Scope.Generation = 1
			case "empty name":
				item.View.DisplayName = ""
			case "empty zone":
				item.View.ReviewTimezone = ""
			case "zero time":
				item.View.CreatedAt = time.Time{}
			case "time range":
				item.View.CreatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
			case "duplicate", "duplicate different dates":
				duplicate := bookListItem(19)
				if mode == "duplicate different dates" {
					duplicate.View.CreatedAt = duplicate.View.CreatedAt.Add(-time.Hour)
				}

				snapshot.Items = append(snapshot.Items, duplicate)
				snapshot.Total = 2
			case "reversed ids", "reversed dates":
				second := bookListItem(20)
				if mode == "reversed dates" {
					second.View.CreatedAt = second.View.CreatedAt.Add(time.Hour)
				}

				snapshot.Items = append(snapshot.Items, second)
				snapshot.Total = 2
			}

			result, err := bookListService(t, snapshot).Execute(context.Background(), bookListRequest())
			if !errors.Is(err, query.ErrUnavailable) || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestListBooksFailureSuppressesResult(t *testing.T) {
	marker := errors.New("original cause")
	modes := []string{
		"authority",
		"authority cancels",
		"reader",
		"commit",
		"nil reader",
		"nil service",
		"cancelled",
		"nil run",
		"nil authority",
	}

	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			run := port.BookListTx(func(ctx context.Context, fn func(context.Context, port.BookListReader) error) error {
				if mode == "authority" || mode == "authority cancels" || mode == "cancelled" {
					t.Fatal("rejected authority/context reached Tx")
				}
				if mode == "nil reader" {
					return fn(ctx, nil)
				}

				reader := bookListReader{
					read: func(context.Context, ident.OwnerID, ident.AccountID, int64, int32) (port.BookListSnapshot, error) {
						if mode == "reader" {
							return bookListSnapshot(), marker
						}

						return bookListSnapshot(), nil
					},
				}
				if err := fn(ctx, reader); err != nil {
					return err
				}

				if mode == "commit" {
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

			service, err := app.NewLister(run, authorize)
			if mode == "nil run" || mode == "nil authority" {
				if !errors.Is(err, query.ErrUnavailable) {
					t.Fatal(err)
				}

				return
			}
			if mode == "nil service" {
				service = nil
			}
			if mode == "cancelled" {
				cancel()
			}

			result, err := service.Execute(ctx, bookListRequest())
			if err == nil || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal("partial success", result, err)
			}

			if mode == "authority" || mode == "reader" || mode == "commit" {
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

func TestListBooksReadsTheRequestedPage(t *testing.T) {
	newest := bookListItem(18)
	newest.View.CreatedAt = newest.View.CreatedAt.Add(time.Hour)

	for _, tc := range []struct {
		name  string
		page  int64
		size  int32
		total int64
		items []port.BookListItem
	}{
		{"full page", 0, 3, 4, []port.BookListItem{newest, bookListItem(20), bookListItem(19)}},
		{"partial last page", 1, 3, 4, []port.BookListItem{bookListItem(17)}},
		{"after the last page", 3, 1, 2, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			reader := bookListReader{
				read: func(_ context.Context, owner ident.OwnerID, parent ident.AccountID, offset int64, size int32) (port.BookListSnapshot, error) {
					calls = append(calls, "read")
					if owner != 7 || parent != 11 || offset != tc.page*int64(tc.size) || size != tc.size {
						t.Fatal("wrong read inputs", owner, parent, offset, size)
					}

					snapshot := bookListSnapshot()
					snapshot.Items, snapshot.Total = tc.items, tc.total
					return snapshot, nil
				},
			}
			s, err := app.NewLister(
				func(ctx context.Context, fn func(context.Context, port.BookListReader) error) error {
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

			request := bookListRequest()
			request.Page, request.Size = tc.page, tc.size
			want := query.BookPage{Items: []query.Book{}, Page: tc.page, Size: tc.size, Total: tc.total}
			for _, item := range tc.items {
				want.Items = append(want.Items, item.View)
			}

			result, err := s.Execute(context.Background(), request)
			if err != nil || !reflect.DeepEqual(result, want) {
				t.Fatal(result, err)
			}
			if !reflect.DeepEqual(calls, []string{"authorize", "begin", "read"}) {
				t.Fatal(calls)
			}
		})
	}
}

// Without items, no later item check can hide these failures.
func TestListBooksRejectsCorruptEmptyPage(t *testing.T) {
	for name, change := range map[string]func(*port.BookListSnapshot){
		"negative total":  func(s *port.BookListSnapshot) { s.Total = -1 },
		"another Account": func(s *port.BookListSnapshot) { s.Parent.ID = 12 },
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := bookListSnapshot()
			snapshot.Items, snapshot.Total = nil, 0
			change(&snapshot)

			result, err := bookListService(t, snapshot).Execute(context.Background(), bookListRequest())
			if !errors.Is(err, query.ErrUnavailable) || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal(result, err)
			}
		})
	}
}
