package bookcreate

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

const parentID = "9223372036854775806"
const traceID = "12345678901234567890123456789012"
const validBody = `{"displayName":"book name","productFamily":"LINEAR_PERPETUAL","positionMode":"ONE_WAY","settlementAsset":"USDT","reviewTimezone":"Asia/Seoul"}`

func requestFor(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "original.Key~")
	r.Header.Set("Authorization", "Bearer service-credential")
	r.Header.Set("X-RefInvest-User-Delegation", "signed-token")
	r.Header.Set("Traceparent", "00-"+traceID+"-1234567890123456-01")
	return r
}

func requireError(t *testing.T, w *httptest.ResponseRecorder, status int, code string, retryable bool) errorResponse {
	t.Helper()
	var got errorResponse
	var fields map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || json.Unmarshal(w.Body.Bytes(), &fields) != nil || len(fields) != 4 ||
		w.Code != status || got.Code != code || got.TraceID != traceID || got.Retryable != retryable || got.Message == "" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("unexpected error response: %d %+v", w.Code, got)
	}
	return got
}

func TestBookPOSTRejectsInvalidPathAndBody(t *testing.T) {
	for _, tc := range []struct {
		name   string
		parent string
		body   string
		adjust func(*http.Request)
		code   string
	}{
		{name: "leading zero", parent: "01"}, {name: "zero", parent: "0"}, {name: "signed", parent: "+1"},
		{name: "overflow", parent: "9223372036854775808"}, {name: "escaped id", parent: "%31"},
		{name: "query", adjust: func(r *http.Request) { r.URL.ForceQuery = true }},
		{name: "extra field", body: validBody[:len(validBody)-1] + `,"ownerId":"91"}`},
		{name: "wrong field case", body: strings.Replace(validBody, "displayName", "DisplayName", 1)},
		{name: "escaped duplicate", body: validBody[:len(validBody)-1] + `,"\u0072eviewTimezone":"UTC"}`},
		{name: "unknown family", body: strings.Replace(validBody, "LINEAR_PERPETUAL", "SPOT", 1)},
		{name: "missing timezone", body: validBody[:strings.Index(validBody, `,"reviewTimezone"`)] + "}"},
		{name: "blank timezone", body: strings.Replace(validBody, "Asia/Seoul", " ", 1)},
		{name: "null timezone", body: strings.Replace(validBody, `"Asia/Seoul"`, "null", 1)},
		{name: "UTF16 101", body: strings.Replace(validBody, "book name", strings.Repeat("😀", 50)+"a", 1)},
		{name: "malformed Unicode", body: strings.Replace(validBody, "book name", `\uD800`, 1)},
		{name: "nul", body: strings.Replace(validBody, "book name", `a\u0000`, 1)},
		{name: "malformed UTF8", body: strings.Replace(validBody, "book name", string([]byte{0xff}), 1)},
		{name: "trailing JSON", body: validBody + "{}"},
		{name: "stream over cap", body: validBody + strings.Repeat(" ", ownertransport.MaxWriteBodyBytes), adjust: func(r *http.Request) { r.ContentLength = -1 }},
		{name: "encoded body", adjust: func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }},
		{name: "duplicate key", adjust: func(r *http.Request) { r.Header.Add("Idempotency-Key", "other") }, code: "IDEMPOTENCY_KEY_INVALID"},
		{name: "invalid key", adjust: func(r *http.Request) { r.Header.Set("Idempotency-Key", "a,b") }, code: "IDEMPOTENCY_KEY_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, body, code := tc.parent, tc.body, tc.code
			if parent == "" {
				parent = parentID
			}
			if body == "" {
				body = validBody
			}
			if code == "" {
				code = "REQUEST_INVALID"
			}

			r := requestFor(accountPrefix+parent+bookSuffix, body)
			if tc.adjust != nil {
				tc.adjust(r)
			}
			handler := New(func(_ context.Context, _ owneradmission.Request, decode func() (command.Command, error)) (command.Result, error) {
				if _, err := decode(); err != nil {
					return command.Result{}, err
				}
				t.Fatal("invalid Book command was decoded")
				return command.Result{}, nil
			}, time.Second)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			requireError(t, w, 400, code, false)
		})
	}
}

func TestBookPOSTExactResponseAndBinding(t *testing.T) {
	date := time.Date(2026, 11, 30, 8, 30, 0, 123456000, time.FixedZone("UTC+9", 9*3600))
	name := strings.Repeat("😀", 50)
	body := strings.Replace(validBody, "book name", name, 1)
	body = strings.Replace(body, "Asia/Seoul", "SystemV/EST5", 1)
	for _, tc := range []struct{ name, account, status string }{
		{"success", parentID, "ACTIVE"}, {"different account", "51", "ACTIVE"}, {"archived", parentID, "ARCHIVED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := New(func(_ context.Context, _ owneradmission.Request, decode func() (command.Command, error)) (command.Result, error) {
				in, err := decode()
				if err != nil || in.OwnerID != "" || in.AccountID != parentID || in.DisplayName != name ||
					in.Key != "original.Key~" || in.ReviewTimezone != "SystemV/EST5" {
					t.Fatal("Book decoder changed input", err)
				}
				return command.Result{ID: "9223372036854775807", AccountID: tc.account, Venue: "BINANCE", Status: tc.status,
					DisplayName: name, ProductFamily: "LINEAR_PERPETUAL", PositionMode: "ONE_WAY", SettlementAsset: "USDT",
					ReviewTimezone: in.ReviewTimezone, CreatedAt: date}, nil
			}, time.Second)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, requestFor(accountPrefix+parentID+bookSuffix, body))
			if tc.name != "success" {
				requireError(t, w, 500, "INTERNAL_ERROR", false)
				return
			}

			var data map[string]string
			if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 9 || data["id"] != "9223372036854775807" ||
				data["tradingAccountId"] != parentID || data["reviewTimezone"] != "SystemV/EST5" || data["createdAt"] != date.UTC().Format(time.RFC3339Nano) ||
				data["status"] != "ACTIVE" || data["venue"] != "BINANCE" || data["positionMode"] != "ONE_WAY" ||
				data["productFamily"] != "LINEAR_PERPETUAL" || data["settlementAsset"] != "USDT" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("incorrect Book 201 response", w.Code, data)
			}
		})
	}
}

func TestBookPOSTBusinessErrorsAndElapsedUnknown(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{command.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED"}, {command.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT"}, {command.ErrDeleted, 410, "RESOURCE_DELETED"},
		{command.ErrInvalidTimezone, 422, "REVIEW_TIMEZONE_INVALID"}, {command.ErrIntegrity, 500, "INTERNAL_ERROR"},
		{command.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"}, {command.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED"}, {command.ErrOutcomeUnknown, 503, "CREATE_BOOK_OUTCOME_UNKNOWN"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			handler := New(func(ctx context.Context, _ owneradmission.Request, _ func() (command.Command, error)) (command.Result, error) {
				if tc.err == command.ErrOutcomeUnknown {
					<-ctx.Done()
					return command.Result{}, errors.Join(tc.err, ctx.Err())
				}
				return command.Result{}, errors.Join(tc.err, errors.New("internal fixture detail"))
			}, 30*time.Millisecond)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, requestFor(accountPrefix+parentID+bookSuffix, validBody))
			got := requireError(t, w, tc.status, tc.code, tc.status == 503 || tc.status == 504)
			if strings.Contains(got.Message, "internal fixture detail") || (tc.err == command.ErrOutcomeUnknown &&
				got.Message != "Book 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.") {
				t.Fatal("incorrect Book error message", got.Message)
			}
		})
	}
}

func TestBookPOSTRejectsOtherRoutesAndPlainHTTP(t *testing.T) {
	handler := New(func(context.Context, owneradmission.Request, func() (command.Command, error)) (command.Result, error) {
		t.Fatal("request crossed the Book transport boundary")
		return command.Result{}, nil
	}, time.Second)
	path := accountPrefix + parentID + bookSuffix
	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodGet, path, nil),
		requestFor("/internal/trading-review/v1/accounts", validBody),
		requestFor(accountPrefix+parentID+"/other"+bookSuffix, validBody),
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatal("Book POST accepted another route", w.Code)
		}
	}
	r := requestFor(path, validBody)
	r.TLS = nil
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	requireError(t, w, 401, "SERVICE_AUTHENTICATION_FAILED", false)
}
