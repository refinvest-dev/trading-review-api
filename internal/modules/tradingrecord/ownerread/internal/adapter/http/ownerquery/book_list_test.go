package ownerquery_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	ownerhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery"
)

const listParent = "9223372036854775806"

// Parser/serializer tests use a small capability spy; signed admission is tested separately.
func bookListOptions(consume func(owneradmission.BookListQuery) (query.BookPage, error)) ownerhttp.Options {
	return ownerhttp.Options{
		Timeout: time.Second,
		ListBooks: func(_ context.Context, _ owneradmission.Request, decode func() (owneradmission.BookListQuery, error)) (query.BookPage, error) {
			input, err := decode()
			if err != nil {
				return query.BookPage{}, err
			}
			return consume(input)
		},
	}
}

func bookListRequest(parent, raw string) *http.Request {
	r := request("accounts/" + parent + "/books")
	r.URL.RawQuery = raw
	return r
}

func emptyBookPage(input owneradmission.BookListQuery) (query.BookPage, error) {
	return query.BookPage{Page: input.Page, Size: input.Size}, nil
}

func bookListItem() query.Book {
	return query.Book{
		ID: "9223372036854775807", AccountID: listParent, DisplayName: "private-internal-name",
		Venue: "BINANCE", ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY",
		SettlementAsset: "USDT", ReviewTimezone: "Asia/Seoul", Status: "ARCHIVED",
		CreatedAt: time.Date(2026, 11, 29, 9, 0, 0, 123456789, time.FixedZone("offset", 9*3600)),
	}
}

func TestBookListCanonicalPathAndPagination(t *testing.T) {
	for _, test := range []struct {
		parent, raw, wantParent string
		page                    int64
		size                    int32
	}{
		{listParent, "", listParent, 0, 20}, {"%31", "%70age=%30&%73ize=%31", "1", 0, 1},
		{"1", "size=100&page=2147483647", "1", 2147483647, 100},
		{"9223372036854775807", "page=1&size=20", "9223372036854775807", 1, 20},
	} {
		t.Run(test.parent+"?"+test.raw, func(t *testing.T) {
			calls := 0
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) {
				calls++
				if input.AccountID != test.wantParent || input.Page != test.page || input.Size != test.size {
					t.Error("path/pagination value changed")
				}
				return emptyBookPage(input)
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(test.parent, test.raw))
			fields := result(t, w)
			if w.Code != 200 || calls != 1 || len(fields) != 4 || string(fields["items"]) != "[]" || string(fields["total"]) != "0" {
				t.Fatal("valid empty Book list rejected", w.Code)
			}
		})
	}
}

func TestBookListRejectsMalformedPathAndQueryBeforeConsumer(t *testing.T) {
	cases := []struct{ parent, raw string }{}
	for _, parent := range []string{"0", "01", "-1", "+1", "%201", "1.0", "1e0", "9223372036854775808", "%2531", "%2F1", "1/2", "%EF%BC%91", ""} {
		cases = append(cases, struct{ parent, raw string }{parent, ""})
	}
	for _, raw := range []string{"page=", "size=", "page", "page=-1", "page=+1", "page=%2B1", "page=01", "page=-0",
		"page=1.0", "page=1e0", "page=2147483648", "size=0", "size=101", "size=020", "size=9999999999999999999",
		"page=%201", "page=1%20", "page=%EF%BC%91", "page=1&page=1", "page=0&%70age=0", "size=1&size=2",
		"ownerId=1", "Page=0", "page=%", "page=%GG", "page=%FF", "%FF=1", "page=%2531", "page=1;size=2", "page=1&&size=20", "&page=1", "page=1&", "=1"} {
		cases = append(cases, struct{ parent, raw string }{listParent, raw})
	}
	for _, test := range cases {
		t.Run(test.parent+"?"+test.raw, func(t *testing.T) {
			calls := 0
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) { calls++; return emptyBookPage(input) })
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(test.parent, test.raw))
			fields := result(t, w)
			if w.Code != 400 || calls != 0 || string(fields["code"]) != `"INVALID_REQUEST"` {
				t.Fatal("malformed Book input reached consumer", w.Code)
			}
		})
	}
}

func TestBookListFramingAndExplicitRouteSelection(t *testing.T) {
	for name, change := range map[string]func(*http.Request){
		"encoded prefix": func(r *http.Request) {
			r.URL.RawPath = "/internal/trading-review/v1/%61ccounts/" + listParent + "/books"
		},
		"encoded suffix": func(r *http.Request) {
			r.URL.RawPath = "/internal/trading-review/v1/accounts/" + listParent + "/%62ooks"
		},
		"encoded delimiter": func(r *http.Request) {
			r.URL.RawPath = "/internal/trading-review/v1/accounts/" + listParent + "%2Fbooks"
		},
		"body":     func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("x")); r.ContentLength = 1 },
		"transfer": func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
		"trailer":  func(r *http.Request) { r.Trailer = http.Header{"X-Extra": []string{"value"}} },
		"encoding": func(r *http.Request) { r.Header.Set("Content-Encoding", "identity") },
		"fragment": func(r *http.Request) { r.URL.Fragment = "x" },
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) { calls++; return emptyBookPage(input) })
			r := bookListRequest(listParent, "")
			change(r)
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, r)
			result(t, w)
			if w.Code != 400 || calls != 0 {
				t.Fatal("framing/alias accepted", w.Code)
			}
		})
	}
	calls := 0
	o := options(&calls)
	h := handler(t, o)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, bookListRequest(listParent, ""))
	if w.Code != 404 || calls != 0 {
		t.Fatal("metadata capability handled an unselected Book list")
	}

	onlyBook := handler(t, bookListOptions(emptyBookPage))
	for _, path := range []string{"accounts", "accounts/1", "books/1"} {
		w := httptest.NewRecorder()
		onlyBook.ServeHTTP(w, request(path))
		if w.Code != 404 {
			t.Fatal("Book-only capability mounted another read", path, w.Code)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodHead} {
		r := bookListRequest(listParent, "")
		r.Method = method
		w := httptest.NewRecorder()
		onlyBook.ServeHTTP(w, r)
		if w.Code != 404 || method == http.MethodHead && w.Body.Len() != 0 {
			t.Fatal("implicit method accepted")
		}
	}
}

func TestBookListNineFieldProjectionAndInt64(t *testing.T) {
	first, second := bookListItem(), bookListItem()
	second.ID = "9007199254740993"
	second.Status = "ACTIVE"
	for _, test := range []struct {
		raw   string
		page  int64
		size  int32
		total int64
		items []query.Book
	}{
		{"", 0, 20, 2, []query.Book{first, second}},
		{"page=2147483647&size=100", 2147483647, 100, 2, nil},
		{"size=1", 0, 1, math.MaxInt64, []query.Book{first}},
	} {
		t.Run(test.raw, func(t *testing.T) {
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) {
				return query.BookPage{Items: test.items, Page: test.page, Size: test.size, Total: test.total}, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(listParent, test.raw))
			fields := result(t, w)
			if w.Code != 200 || len(fields) != 4 || string(fields["total"]) != strconv.FormatInt(test.total, 10) {
				t.Fatal("page/int64 changed")
			}
			var items []map[string]json.RawMessage
			if json.Unmarshal(fields["items"], &items) != nil || len(items) != len(test.items) {
				t.Fatal("invalid public items")
			}
			for _, item := range items {
				if len(item) != 9 || item["displayName"] != nil || item["latestRevisionId"] != nil || item["latestAnalysisRunId"] != nil ||
					string(item["tradingAccountId"]) != `"`+listParent+`"` || string(item["createdAt"]) != `"2026-11-29T00:00:00.123456789Z"` {
					t.Fatal("Book metadata projection/time changed")
				}
			}
			if strings.Contains(w.Body.String(), "private-internal-name") {
				t.Fatal("internal metadata leaked")
			}
		})
	}
}

func TestBookListInvalidResultsCannotBecomePartialSuccess(t *testing.T) {
	for name, change := range map[string]func(*query.BookPage){
		"page echo": func(p *query.BookPage) { p.Page = 1 }, "size echo": func(p *query.BookPage) { p.Size = 2 },
		"negative total": func(p *query.BookPage) { p.Total = -1 }, "missing row": func(p *query.BookPage) { p.Items = nil },
		"extra row":       func(p *query.BookPage) { p.Items = append(p.Items, bookListItem()) },
		"overflow ID":     func(p *query.BookPage) { p.Items[0].ID = "9223372036854775808" },
		"leading zero ID": func(p *query.BookPage) { p.Items[0].ID = "01" }, "zero ID": func(p *query.BookPage) { p.Items[0].ID = "0" },
		"parent mismatch": func(p *query.BookPage) { p.Items[0].AccountID = "1" },
		"venue":           func(p *query.BookPage) { p.Items[0].Venue = "other" },
		"product":         func(p *query.BookPage) { p.Items[0].ProductFamily = "SPOT" },
		"mode":            func(p *query.BookPage) { p.Items[0].PositionMode = "HEDGE" },
		"asset":           func(p *query.BookPage) { p.Items[0].SettlementAsset = "BTC" },
		"deleted":         func(p *query.BookPage) { p.Items[0].Status = "DELETION_FAILED" },
		"empty timezone":  func(p *query.BookPage) { p.Items[0].ReviewTimezone = "" },
		"invalid UTF8":    func(p *query.BookPage) { p.Items[0].ReviewTimezone = string([]byte{255}) },
		"control":         func(p *query.BookPage) { p.Items[0].ReviewTimezone = "private\nzone" },
		"zero timestamp":  func(p *query.BookPage) { p.Items[0].CreatedAt = time.Time{} },
		"UTC year below range": func(p *query.BookPage) {
			p.Items[0].CreatedAt = time.Date(1, 1, 1, 0, 0, 0, 1, time.FixedZone("offset", 3600))
		},
		"UTC year above range": func(p *query.BookPage) {
			p.Items[0].CreatedAt = time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("offset", -3600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) {
				p := query.BookPage{Items: []query.Book{bookListItem()}, Page: input.Page, Size: input.Size, Total: 1}
				change(&p)
				return p, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(listParent, "size=1"))
			fields := result(t, w)
			if w.Code != 503 || fields["items"] != nil || strings.Contains(w.Body.String(), "private") {
				t.Fatal("invalid projection returned success")
			}
		})
	}
	for _, kind := range []string{"duplicate", "ID order", "time order"} {
		t.Run(kind, func(t *testing.T) {
			a, b := bookListItem(), bookListItem()
			if kind == "ID order" {
				a.ID = "1"
			} else if kind == "time order" {
				b.ID = "1"
				b.CreatedAt = b.CreatedAt.Add(time.Second)
			}
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) {
				return query.BookPage{Items: []query.Book{a, b}, Page: 0, Size: 20, Total: 2}, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(listParent, ""))
			if w.Code != 503 {
				t.Fatal("unstable/duplicate list accepted")
			}
		})
	}
}

func TestBookListParentErrorsAndDeadlineRemainDistinct(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND"}, {query.ErrDeleted, 410, "RESOURCE_DELETED"},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"},
		{errors.New("private SQL diagnostic"), 503, "OWNER_QUERY_UNAVAILABLE"},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED"},
	} {
		t.Run(test.code, func(t *testing.T) {
			o := bookListOptions(func(owneradmission.BookListQuery) (query.BookPage, error) { return query.BookPage{}, test.err })
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(listParent, ""))
			fields := result(t, w)
			if w.Code != test.status || string(fields["code"]) != `"`+test.code+`"` || strings.Contains(w.Body.String(), "private") {
				t.Fatal("Book error reclassified")
			}
		})
	}
	o := bookListOptions(emptyBookPage)
	o.ListBooks = func(ctx context.Context, _ owneradmission.Request, decode func() (owneradmission.BookListQuery, error)) (query.BookPage, error) {
		<-ctx.Done()
		return query.BookPage{}, ctx.Err()
	}
	o.Timeout = time.Millisecond
	w := httptest.NewRecorder()
	handler(t, o).ServeHTTP(w, bookListRequest(listParent, ""))
	if w.Code != 504 {
		t.Fatal("request deadline not enforced")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	w = httptest.NewRecorder()
	handler(t, bookListOptions(emptyBookPage)).ServeHTTP(w, bookListRequest(listParent, "").WithContext(canceled))
	if w.Body.Len() != 0 {
		t.Fatal("canceled request wrote a result")
	}
}

func TestBookListBoundedEncodingAcceptsValid100AndRejectsEscapedOversize(t *testing.T) {
	item := bookListItem()
	// Independent wire fixture computes the nine-field encoded overhead, including UTC nanoseconds.
	wire := map[string]any{"id": item.ID, "tradingAccountId": item.AccountID, "venue": item.Venue,
		"productFamily": item.ProductFamily, "positionMode": item.PositionMode, "settlementAsset": item.SettlementAsset,
		"reviewTimezone": "", "status": item.Status, "createdAt": item.CreatedAt.UTC()}
	overhead, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	maximum := strings.Repeat("x", (16<<10)-len(overhead))
	for _, test := range []struct {
		name, text    string
		count, status int
	}{
		{"exact item boundary", maximum, 1, 200}, {"max100", maximum, 100, 200},
		{"item cap plus one", maximum + "x", 1, 503}, {"escaped item cap", strings.Repeat("<", 3000), 1, 503},
		{"raw string cap", strings.Repeat("x", 17000), 1, 503},
	} {
		t.Run(test.name, func(t *testing.T) {
			o := bookListOptions(func(input owneradmission.BookListQuery) (query.BookPage, error) {
				items := make([]query.Book, test.count)
				for i := range items {
					items[i] = item
					items[i].ID = strconv.FormatInt(math.MaxInt64-int64(i), 10)
					items[i].ReviewTimezone = test.text
				}
				return query.BookPage{Items: items, Page: input.Page, Size: input.Size, Total: int64(test.count)}, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, bookListRequest(listParent, "size=100"))
			fields := result(t, w)
			if w.Code != test.status || w.Body.Len() > 2<<20 {
				t.Fatal("encoded limits violated", w.Code, w.Body.Len())
			}
			if test.status == 200 && fields["items"] == nil || test.status != 200 && fields["items"] != nil {
				t.Fatal("partial response escaped")
			}
			if test.count == 100 && w.Body.Len() <= 16<<10 {
				t.Fatal("100-item fixture did not cross single body cap")
			}
		})
	}
}
