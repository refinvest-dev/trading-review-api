package ownerquery_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	ownerhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery"
)

func listOptions(consume func(owneradmission.AccountListQuery) (query.AccountPage, error)) ownerhttp.Options {
	return ownerhttp.Options{Timeout: time.Second,
		ListAccounts: func(_ context.Context, _ owneradmission.Request, decode func() (owneradmission.AccountListQuery, error)) (query.AccountPage, error) {
			input, err := decode()
			if err != nil {
				return query.AccountPage{}, err
			}
			return consume(input)
		},
	}
}

func emptyPage(input owneradmission.AccountListQuery) (query.AccountPage, error) {
	return query.AccountPage{Page: input.Page, Size: input.Size}, nil
}

func listRequest(raw string) *http.Request {
	r := request("accounts")
	r.URL.RawQuery = raw
	return r
}

func listItem() query.Account {
	return query.Account{ID: "9223372036854775807", Venue: "BINANCE", DisplayName: "계정 <&>", Status: "ARCHIVED",
		CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 123456000, time.FixedZone("offset", 9*3600))}
}

func TestAccountListCanonicalQueryAndDefaults(t *testing.T) {
	for _, test := range []struct {
		raw  string
		page int64
		size int32
	}{
		{"", 0, 20}, {"page=0", 0, 20}, {"size=1", 0, 1}, {"page=2147483647&size=100", 2147483647, 100},
		{"size=100&page=2", 2, 100}, {"%70age=%31&%73ize=%32%30", 1, 20},
	} {
		t.Run(test.raw, func(t *testing.T) {
			calls := 0
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
				calls++
				if q.Page != test.page || q.Size != test.size {
					t.Error("query normalized incorrectly")
				}
				return emptyPage(q)
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest(test.raw))
			fields := result(t, w)
			if w.Code != 200 || calls != 1 || len(fields) != 4 || string(fields["items"]) != "[]" || string(fields["total"]) != "0" {
				t.Fatal("valid empty page failed", w.Code, w.Body.String())
			}
		})
	}
}

func TestAccountListMalformedQueryNeverReachesReader(t *testing.T) {
	for _, raw := range []string{
		"page=", "size=", "page", "size", "page=-1", "page=+1", "page=%2B1", "page=01", "page=-0",
		"page=1.0", "page=1e0", "page=2147483648", "size=0", "size=101", "size=020", "size=9999999999999999999",
		"page=%201", "page=1%20", "page=%EF%BC%91", "page=1&page=1", "page=0&%70age=0", "size=1&size=2",
		"ownerId=1", "Page=0", "page=%", "page=%GG", "page=%FF", "%FF=1", "page=%2531", "page=1;size=2",
		"page=1&&size=20", "&page=1", "page=1&", "=1",
	} {
		t.Run(raw, func(t *testing.T) {
			calls := 0
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) { calls++; return emptyPage(q) })
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest(raw))
			fields := result(t, w)
			if w.Code != 400 || calls != 0 || string(fields["code"]) != `"INVALID_REQUEST"` {
				t.Fatal("malformed query accepted", w.Code)
			}
		})
	}
}

func TestAccountListFramingAndExplicitRouteSelection(t *testing.T) {
	for name, mutate := range map[string]func(*http.Request){
		"encoded path": func(r *http.Request) { r.URL.RawPath = "/internal/trading-review/v1/%61ccounts" },
		"body":         func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("x")); r.ContentLength = 1 },
		"trailer":      func(r *http.Request) { r.Trailer = http.Header{"X-Extra": []string{"value"}} },
		"encoding":     func(r *http.Request) { r.Header.Set("Content-Encoding", "identity") },
		"fragment":     func(r *http.Request) { r.URL.Fragment = "x" },
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) { calls++; return emptyPage(q) })
			r := listRequest("")
			mutate(r)
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, r)
			if w.Code != 400 || calls != 0 {
				t.Fatal("invalid request framing accepted")
			}
		})
	}
	calls := 0
	w := httptest.NewRecorder()
	handler(t, options(&calls)).ServeHTTP(w, listRequest(""))
	if w.Code != 404 || calls != 0 {
		t.Fatal("metadata-only handler implicitly enabled list")
	}

	for _, path := range []string{"accounts/1", "books/1", "accounts/"} {
		w := httptest.NewRecorder()
		handler(t, listOptions(emptyPage)).ServeHTTP(w, request(path))
		if w.Code != 404 {
			t.Fatal("list-only capability exposed another route")
		}
	}
}

func TestAccountListDTOBigintsOrderingAndBeyondPage(t *testing.T) {
	first := listItem()
	second := first
	second.ID = "9007199254740993"
	second.Status = "ACTIVE"
	o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
		p := query.AccountPage{Page: q.Page, Size: q.Size, Total: 9223372036854775807}
		if q.Page == 0 {
			p.Items = []query.Account{first, second}
		}
		// The maximum page is beyond a finite total in this independent case.
		if q.Page > 0 {
			p.Total = 2
		}
		return p, nil
	})
	for _, raw := range []string{"page=0&size=2", "page=2147483647&size=100"} {
		w := httptest.NewRecorder()
		handler(t, o).ServeHTTP(w, listRequest(raw))
		fields := result(t, w)
		if w.Code != 200 {
			t.Fatal("valid page failed", w.Body.String())
		}
		if strings.HasPrefix(raw, "page=0&") {
			var items []map[string]json.RawMessage
			if json.Unmarshal(fields["items"], &items) != nil || len(items) != 2 || len(items[0]) != 5 ||
				string(fields["total"]) != "9223372036854775807" || string(items[0]["id"]) != `"9223372036854775807"` ||
				string(items[1]["id"]) != `"9007199254740993"` || string(items[0]["createdAt"]) != `"2026-11-28T00:00:00.123456Z"` {
				t.Fatal("DTO lost bigint/UTC/shape")
			}
		} else if string(fields["items"]) != "[]" || string(fields["total"]) != "2" {
			t.Fatal("beyond page lost actual total")
		}
	}
}

func TestAccountListInvalidResultFailsBeforeSuccess(t *testing.T) {
	for name, mutate := range map[string]func(*query.AccountPage){
		"page echo":        func(p *query.AccountPage) { p.Page = 1 },
		"size echo":        func(p *query.AccountPage) { p.Size = 2 },
		"negative total":   func(p *query.AccountPage) { p.Total = -1 },
		"missing item":     func(p *query.AccountPage) { p.Items = nil },
		"extra item":       func(p *query.AccountPage) { p.Items = append(p.Items, listItem()) },
		"numeric overflow": func(p *query.AccountPage) { p.Items[0].ID = "9223372036854775808" },
		"leading zero":     func(p *query.AccountPage) { p.Items[0].ID = "01" },
		"zero ID":          func(p *query.AccountPage) { p.Items[0].ID = "0" },
		"venue":            func(p *query.AccountPage) { p.Items[0].Venue = "other" },
		"deleted state":    func(p *query.AccountPage) { p.Items[0].Status = "DELETION_PENDING" },
		"empty name":       func(p *query.AccountPage) { p.Items[0].DisplayName = "" },
		"UTF8":             func(p *query.AccountPage) { p.Items[0].DisplayName = string([]byte{255}) },
		"control":          func(p *query.AccountPage) { p.Items[0].DisplayName = "private\nname" },
		"zero timestamp":   func(p *query.AccountPage) { p.Items[0].CreatedAt = time.Time{} },
		"timestamp range":  func(p *query.AccountPage) { p.Items[0].CreatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) },
	} {
		t.Run(name, func(t *testing.T) {
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
				p := query.AccountPage{Items: []query.Account{listItem()}, Page: q.Page, Size: q.Size, Total: 1}
				mutate(&p)
				return p, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest("size=1"))
			fields := result(t, w)
			if w.Code != 503 || fields["items"] != nil || strings.Contains(w.Body.String(), "private") {
				t.Fatal("invalid result leaked success/body")
			}
		})
	}
	for _, kind := range []string{"duplicate", "ID order", "time order"} {
		t.Run(kind, func(t *testing.T) {
			first, second := listItem(), listItem()
			if kind == "ID order" {
				first.ID = "1"
			}
			if kind == "time order" {
				second.ID = "1"
				second.CreatedAt = first.CreatedAt.Add(time.Second)
			}
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
				return query.AccountPage{Items: []query.Account{first, second}, Size: 2, Total: 2}, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest("size=2"))
			if w.Code != 503 || strings.Contains(w.Body.String(), "items") {
				t.Fatal("invalid ordering/duplicates accepted")
			}
		})
	}
}

func TestAccountListItemBudgetAndLargePage(t *testing.T) {
	item := listItem()
	item.CreatedAt = item.CreatedAt.UTC()
	item.DisplayName = "x"
	encoded := func(name string) int {
		body, _ := json.Marshal(struct {
			ID          string    `json:"id"`
			Venue       string    `json:"venue"`
			DisplayName string    `json:"displayName"`
			Status      string    `json:"status"`
			CreatedAt   time.Time `json:"createdAt"`
		}{item.ID, item.Venue, name, item.Status, item.CreatedAt})
		return len(body)
	}
	base := encoded("")
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprintf("item bytes %d", (16<<10)+extra), func(t *testing.T) {
			value := item
			value.DisplayName = strings.Repeat("x", (16<<10)-base+extra)
			if encoded(value.DisplayName) != (16<<10)+extra {
				t.Fatal("invalid boundary fixture")
			}
			o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
				return query.AccountPage{Items: []query.Account{value}, Size: 1, Total: 1}, nil
			})
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest("size=1"))
			want := 200
			if extra > 0 {
				want = 503
			}
			if w.Code != want {
				t.Fatal("item byte boundary incorrect", w.Code)
			}
		})
	}
	for _, name := range []string{strings.Repeat("<", 3000), strings.Repeat("한", 5500)} {
		o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
			value := item
			value.DisplayName = name
			return query.AccountPage{Items: []query.Account{value}, Size: 1, Total: 1}, nil
		})
		w := httptest.NewRecorder()
		handler(t, o).ServeHTTP(w, listRequest("size=1"))
		if w.Code != 503 {
			t.Fatal("escaped/UTF8 bytes bypassed item budget")
		}
	}
	o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) {
		items := make([]query.Account, 100)
		for i := range items {
			items[i] = item
			items[i].ID = fmt.Sprint(100 - i)
			items[i].DisplayName = strings.Repeat("x", (16<<10)-base)
		}
		return query.AccountPage{Items: items, Size: 100, Total: 100}, nil
	})
	w := httptest.NewRecorder()
	handler(t, o).ServeHTTP(w, listRequest("size=100"))
	if w.Code != 200 || w.Body.Len() < 1600000 || w.Body.Len() > 2<<20 {
		t.Fatal("list inherited metadata cap or exceeded whole budget")
	}
}

func TestAccountListErrorsAndCancellationDoNotBecomeEmptySuccess(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
	}{
		{query.ErrNotFound, 503}, {query.ErrDeleted, 503}, {errors.New("sensitive backend detail"), 503},
		{owneradmission.ErrMemberDenied, 403}, {owneradmission.ErrForbidden, 403}, {owneradmission.ErrDelegation, 401},
		{owneradmission.ErrAuthorityUnavailable, 503}, {context.DeadlineExceeded, 504},
	} {
		t.Run(test.err.Error(), func(t *testing.T) {
			o := listOptions(func(owneradmission.AccountListQuery) (query.AccountPage, error) { return query.AccountPage{}, test.err })
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, listRequest(""))
			if w.Code != test.status || strings.Contains(w.Body.String(), "sensitive") || strings.Contains(w.Body.String(), "items") {
				t.Fatal("error became success/leaked", w.Code)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	o := listOptions(func(q owneradmission.AccountListQuery) (query.AccountPage, error) { cancel(); return emptyPage(q) })
	w := httptest.NewRecorder()
	handler(t, o).ServeHTTP(w, listRequest("").WithContext(ctx))
	if w.Body.Len() != 0 {
		t.Fatal("cancelled request wrote a body")
	}

	o = listOptions(emptyPage)
	o.ListAccounts = func(context.Context, owneradmission.Request, func() (owneradmission.AccountListQuery, error)) (query.AccountPage, error) {
		return query.AccountPage{}, nil
	}
	w = httptest.NewRecorder()
	handler(t, o).ServeHTTP(w, listRequest(""))
	if w.Code != 503 {
		t.Fatal("consumer bypassed required query decoding")
	}
}
