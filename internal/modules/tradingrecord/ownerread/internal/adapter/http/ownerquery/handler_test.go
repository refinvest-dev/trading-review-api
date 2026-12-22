package ownerquery_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	ownerhttp "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ownerread/internal/adapter/http/ownerquery"
)

const prefix = "https://go.invalid/internal/trading-review/v1/"

func request(path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, prefix+path, nil)
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", "header.claims.signature")
	return r
}

func options(queries *int) ownerhttp.Options {
	created := time.Date(2026, 11, 24, 18, 0, 0, 123456000, time.FixedZone("offset", 9*3600))
	return ownerhttp.Options{
		Timeout: time.Second,
		Account: func(_ context.Context, _ owneradmission.Request, decode func() (string, error)) (query.Account, error) {
			id, err := decode()
			if err != nil {
				return query.Account{}, err
			}
			(*queries)++
			return query.Account{ID: id, Venue: "BINANCE", DisplayName: "account", Status: "ACTIVE", CreatedAt: created}, nil
		},
		Book: func(_ context.Context, _ owneradmission.Request, decode func() (string, error)) (query.Book, error) {
			id, err := decode()
			if err != nil {
				return query.Book{}, err
			}
			(*queries)++
			return query.Book{ID: id, AccountID: "9223372036854775806", DisplayName: "private-name", Venue: "BINANCE",
				ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY", SettlementAsset: "USDT", ReviewTimezone: "UTC",
				Status: "ARCHIVED", CreatedAt: created}, nil
		},
	}
}

func handler(t *testing.T, o ownerhttp.Options) http.Handler {
	t.Helper()
	h, err := ownerhttp.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func result(t *testing.T, w *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("WWW-Authenticate") != "" || w.Header().Get("Location") != "" {
		t.Fatal("unsafe response headers")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &fields) != nil {
		t.Fatal("response is not JSON")
	}
	return fields
}

func TestExplicitDTOsPreserveBigintAndUTCWithoutInternalFields(t *testing.T) {
	for _, kind := range []string{"accounts", "books"} {
		calls := 0
		w := httptest.NewRecorder()
		handler(t, options(&calls)).ServeHTTP(w, request(kind+"/9223372036854775807"))
		fields := result(t, w)
		wantFields := 5
		if kind == "books" {
			wantFields = 9
			if string(fields["tradingAccountId"]) != `"9223372036854775806"` || fields["displayName"] != nil {
				t.Fatal("Book exposed internal projection or lost parent ID")
			}
		}
		if w.Code != 200 || calls != 1 || len(fields) != wantFields || string(fields["id"]) != `"9223372036854775807"` ||
			string(fields["createdAt"]) != `"2026-11-24T09:00:00.123456Z"` {
			t.Fatal("unexpected metadata DTO")
		}
	}
}

func TestHeaderFramingAndTLSRejectBeforeAdmission(t *testing.T) {
	for name, change := range map[string]func(*http.Request){
		"plaintext":                 func(r *http.Request) { r.TLS = nil },
		"old TLS":                   func(r *http.Request) { r.TLS.Version = 0x0302 },
		"missing service":           func(r *http.Request) { r.Header.Del("Authorization") },
		"duplicate service":         func(r *http.Request) { r.Header.Add("Authorization", r.Header.Get("Authorization")) },
		"case duplicate service":    func(r *http.Request) { r.Header["authorization"] = []string{r.Header.Get("Authorization")} },
		"merged service":            func(r *http.Request) { r.Header.Set("Authorization", "Bearer value, Bearer value") },
		"long service":              func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 129)) },
		"duplicate delegation":      func(r *http.Request) { r.Header.Add("X-RefInvest-User-Delegation", "other.token.value") },
		"case duplicate delegation": func(r *http.Request) { r.Header["x-refinvest-user-delegation"] = []string{"other.token.value"} },
		"long delegation":           func(r *http.Request) { r.Header.Set("X-RefInvest-User-Delegation", strings.Repeat("A", 4097)) },
		"missing delegation":        func(r *http.Request) { r.Header.Del("X-RefInvest-User-Delegation") },
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			r := request("accounts/1")
			change(r)
			w := httptest.NewRecorder()
			handler(t, options(&calls)).ServeHTTP(w, r)
			if w.Code != 401 || calls != 0 {
				t.Fatal("invalid transport/header crossed admission")
			}
			result(t, w)
		})
	}
}

type unreadableBody struct{}

func (unreadableBody) Read([]byte) (int, error) { panic("GET body must never be read") }
func (unreadableBody) Close() error             { return nil }

func TestInvalidGETInputDoesNotStartQueryOrReadBody(t *testing.T) {
	for name, change := range map[string]func(*http.Request){
		"zero":         func(r *http.Request) { r.URL.Path += "0" },
		"negative":     func(r *http.Request) { r.URL.Path += "-1" },
		"leading zero": func(r *http.Request) { r.URL.Path += "01" },
		"overflow":     func(r *http.Request) { r.URL.Path += "9223372036854775808" },
		"empty":        func(*http.Request) {},
		"fraction":     func(r *http.Request) { r.URL.Path += "1.0" },
		"slash":        func(r *http.Request) { r.URL.Path += "1/" },
		"query": func(r *http.Request) {
			r.URL.Path += "1"
			r.URL.RawQuery = "ownerId=2"
		},
		"empty query": func(r *http.Request) {
			r.URL.Path += "1"
			r.URL.ForceQuery = true
		},
		"encoded ID": func(r *http.Request) {
			r.URL.Path += "1"
			r.URL.RawPath = "/internal/trading-review/v1/accounts/%31"
		},
		"body": func(r *http.Request) {
			r.URL.Path += "1"
			r.Body = unreadableBody{}
			r.ContentLength = 100
		},
		"chunked": func(r *http.Request) {
			r.URL.Path += "1"
			r.TransferEncoding = []string{"chunked"}
		},
		"encoding": func(r *http.Request) {
			r.URL.Path += "1"
			r.Header.Set("Content-Encoding", "gzip")
		},
		"trailer": func(r *http.Request) {
			r.URL.Path += "1"
			r.Trailer = http.Header{"X-Trailer": []string{"value"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			queries := 0
			r := request("accounts/")
			change(r)
			w := httptest.NewRecorder()
			handler(t, options(&queries)).ServeHTTP(w, r)
			if w.Code != 400 || queries != 0 {
				t.Fatal("invalid GET input started a query")
			}
			result(t, w)
		})
	}
}

func TestErrorRegistryDoesNotExposePartialResultsOrCauses(t *testing.T) {
	for _, c := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{query.ErrInvalidArgument, 400, "INVALID_REQUEST", false},
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{query.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
		{errors.New("SQL token credential metadata"), 503, "OWNER_QUERY_UNAVAILABLE", true},
	} {
		t.Run(c.code, func(t *testing.T) {
			queries := 0
			o := options(&queries)
			o.Account = func(context.Context, owneradmission.Request, func() (string, error)) (query.Account, error) {
				return query.Account{ID: "partial"}, c.err
			}
			r := request("accounts/1")
			r.Header.Set("traceparent", "00-12345678901234567890123456789012-1234567890123456-01")
			w := httptest.NewRecorder()
			handler(t, o).ServeHTTP(w, r)
			fields := result(t, w)
			if len(fields) != 4 || w.Code != c.status || string(fields["code"]) != `"`+c.code+`"` ||
				string(fields["traceId"]) != `"12345678901234567890123456789012"` || string(fields["retryable"]) != map[bool]string{true: "true", false: "false"}[c.retryable] ||
				strings.Contains(w.Body.String(), "partial") || strings.Contains(w.Body.String(), "SQL") {
				t.Fatal("unsafe error mapping")
			}
		})
	}
}

func TestUnsupportedRoutesMethodsAndBudgetsCannotReachMetadata(t *testing.T) {
	for _, kind := range []string{"HEAD", "POST", "unknown", "oversize headers", "oversize target"} {
		queries := 0
		r := request("accounts/1")
		want := 404
		switch kind {
		case "HEAD", "POST":
			r.Method = kind
		case "unknown":
			r.URL.Path = "/unrelated"
		case "oversize headers":
			r.Header.Set("X-Padding", strings.Repeat("x", 16<<10))
			want = 400
		case "oversize target":
			r.URL.Path += strings.Repeat("1", 256)
			want = 400
		}
		w := httptest.NewRecorder()
		handler(t, options(&queries)).ServeHTTP(w, r)
		if w.Code != want || queries != 0 || w.Header().Get("Location") != "" || kind == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("unsupported request invoked metadata")
		}
	}
}

func TestCancellationDeadlineAndSerializationFailureDoNotReturnSuccess(t *testing.T) {
	for _, kind := range []string{"cancel", "deadline", "preexpired", "serialization"} {
		queries := 0
		o := options(&queries)
		if kind == "deadline" {
			o.Timeout = 10 * time.Millisecond
		}
		r := request("accounts/1")
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		if kind == "preexpired" {
			ctx, cancel = context.WithDeadline(r.Context(), time.Now().Add(-time.Second))
			defer cancel()
		}
		r = r.WithContext(ctx)
		o.Account = func(ctx context.Context, _ owneradmission.Request, _ func() (string, error)) (query.Account, error) {
			switch kind {
			case "cancel":
				cancel()
			case "deadline":
				<-ctx.Done()
			}
			return query.Account{ID: "partial", CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}, nil
		}
		w := httptest.NewRecorder()
		handler(t, o).ServeHTTP(w, r)
		if kind == "cancel" {
			if w.Body.Len() != 0 {
				t.Fatal("canceled read returned payload")
			}
			continue
		}
		want := 503
		if kind == "deadline" || kind == "preexpired" {
			want = 504
		}
		if w.Code != want || strings.Contains(w.Body.String(), "partial") {
			t.Fatal("failed read returned a partial success")
		}
	}
}

func TestUnboundedOrInvalidUnicodeProjectionFailsBeforeJSONSuccess(t *testing.T) {
	for _, value := range []string{strings.Repeat("x", (16<<10)+1), "bad\xffvalue", strings.Repeat("\x00", 4000)} {
		queries := 0
		o := options(&queries)
		o.Account = func(context.Context, owneradmission.Request, func() (string, error)) (query.Account, error) {
			return query.Account{ID: "1", DisplayName: value, CreatedAt: time.Now()}, nil
		}
		w := httptest.NewRecorder()
		handler(t, o).ServeHTTP(w, request("accounts/1"))
		if w.Code != 503 || strings.Contains(w.Body.String(), "displayName") {
			t.Fatal("projection budget/Unicode repair produced success")
		}
	}
}
