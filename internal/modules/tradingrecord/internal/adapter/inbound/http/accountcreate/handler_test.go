package accountcreate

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

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

const traceID = "12345678901234567890123456789012"
const validBody = `{"venue":"BINANCE","displayName":"name"}`

func requestFor(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "original.Key~")
	r.Header.Set("Authorization", "Bearer service-credential")
	r.Header.Set("X-RefInvest-User-Delegation", "signed-token")
	r.Header.Set("Traceparent", "00-"+traceID+"-1234567890123456-01")
	return r
}

func readError(t *testing.T, w *httptest.ResponseRecorder, status int, code string, retryable bool) errorResponse {
	t.Helper()
	var got errorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != status || got.Code != code || got.TraceID != traceID || got.Retryable != retryable ||
		got.Message == "" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("incorrect error contract: %d %+v", w.Code, got)
	}
	return got
}

func TestAccountPOSTRejectsMalformedInput(t *testing.T) {
	for _, test := range []struct {
		name, body string
		mutate     func(*http.Request)
		code       string
	}{
		{"unknown owner", `{"venue":"BINANCE","displayName":"a","ownerId":"42"}`, nil, "REQUEST_INVALID"},
		{"missing name", `{"venue":"BINANCE"}`, nil, "REQUEST_INVALID"},
		{"null", `{"venue":"BINANCE","displayName":null}`, nil, "REQUEST_INVALID"},
		{"number", `{"venue":"BINANCE","displayName":15}`, nil, "REQUEST_INVALID"},
		{"case variant", `{"venue":"BINANCE","DisplayName":"a"}`, nil, "REQUEST_INVALID"},
		{"escaped duplicate", `{"venue":"BINANCE","displayName":"a","\u0064isplayName":"b"}`, nil, "REQUEST_INVALID"},
		{"bad venue", `{"venue":"binance","displayName":"a"}`, nil, "REQUEST_INVALID"},
		{"unpaired Unicode", `{"venue":"BINANCE","displayName":"\uD800"}`, nil, "REQUEST_INVALID"},
		{"NUL", `{"venue":"BINANCE","displayName":"a\u0000"}`, nil, "REQUEST_INVALID"},
		{"invalid UTF8", `{"venue":"BINANCE","displayName":"` + string([]byte{0xff}) + `"}`, nil, "REQUEST_INVALID"},
		{"UTF16 101", `{"venue":"BINANCE","displayName":"` + strings.Repeat("😀", 50) + `a"}`, nil, "REQUEST_INVALID"},
		{"additional root", validBody + "{}", nil, "REQUEST_INVALID"},
		{"oversized body", validBody + strings.Repeat(" ", ownertransport.MaxWriteBodyBytes), func(r *http.Request) { r.ContentLength = -1 }, "REQUEST_INVALID"},
		{"encoded body", validBody, func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }, "REQUEST_INVALID"},
		{"invalid media", validBody, func(r *http.Request) { r.Header.Set("Content-Type", "application/json; other=wrong") }, "REQUEST_INVALID"},
		{"query", validBody, func(r *http.Request) { r.URL.RawQuery = "ownerId=42" }, "REQUEST_INVALID"},
		{"encoded path", validBody, func(r *http.Request) { r.URL.RawPath = "/internal/trading-review/v1/%61ccounts" }, "REQUEST_INVALID"},
		{"missing key", validBody, func(r *http.Request) { r.Header.Del("Idempotency-Key") }, "IDEMPOTENCY_KEY_INVALID"},
		{"duplicate key", validBody, func(r *http.Request) { r.Header.Add("Idempotency-Key", "again") }, "IDEMPOTENCY_KEY_INVALID"},
		{"illegal key", validBody, func(r *http.Request) { r.Header.Set("Idempotency-Key", "a,b") }, "IDEMPOTENCY_KEY_INVALID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := New(func(_ context.Context, _ owneradmission.Request, decode func() (command.Command, error)) (command.Result, error) {
				_, err := decode()
				if err == nil {
					t.Fatal("invalid request reached the command")
				}
				return command.Result{}, err
			}, time.Second)
			r := requestFor(test.body)
			if test.mutate != nil {
				test.mutate(r)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			readError(t, w, 400, test.code, false)
		})
	}
}

func TestAccountPOSTPreservesInputAndWritesBoundedCreatedDTO(t *testing.T) {
	for _, name := range []string{"  e\u0301  ", strings.Repeat("😀", 50), "�"} {
		t.Run(name, func(t *testing.T) {
			timestamp := time.Date(2026, 11, 30, 8, 9, 10, 123456000, time.FixedZone("UTC+9", 9*3600))
			handler := New(func(_ context.Context, _ owneradmission.Request, decode func() (command.Command, error)) (command.Result, error) {
				in, err := decode()
				if err != nil || in.OwnerID != "" || in.DisplayName != name || in.Key != "original.Key~" || in.Venue != "BINANCE" {
					t.Fatal("decoder changed the command or populated owner", err)
				}
				return command.Result{ID: "9223372036854775807", Venue: "BINANCE", DisplayName: name, Status: "ARCHIVED", CreatedAt: timestamp}, nil
			}, time.Second)
			w := httptest.NewRecorder()
			data, err := json.Marshal(createRequest{Venue: "BINANCE", DisplayName: name})
			if err != nil {
				t.Fatal(err)
			}
			handler.ServeHTTP(w, requestFor(string(data)))
			var got accountResponse
			if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &got) != nil ||
				got.DisplayName != name || got.ID != "9223372036854775807" || got.Status != "ARCHIVED" ||
				!got.CreatedAt.Equal(timestamp) || !strings.HasSuffix(got.CreatedAt.Format(time.RFC3339), "Z") ||
				w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("incorrect result: %d %+v", w.Code, got)
			}
		})
	}
}

func TestAccountPOSTErrorRegistryAndUnknownPrecedence(t *testing.T) {
	for _, test := range []struct {
		cause     error
		status    int
		code      string
		retryable bool
	}{
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{command.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{command.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{command.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{command.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{command.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{command.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
		{errors.Join(command.ErrOutcomeUnknown, context.DeadlineExceeded), 503, "CREATE_ACCOUNT_OUTCOME_UNKNOWN", true},
	} {
		t.Run(test.code, func(t *testing.T) {
			handler := New(func(_ context.Context, _ owneradmission.Request, _ func() (command.Command, error)) (command.Result, error) {
				return command.Result{}, errors.Join(test.cause, errors.New("private DB diagnostic"))
			}, time.Second)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, requestFor(validBody))
			got := readError(t, w, test.status, test.code, test.retryable)
			if strings.Contains(w.Body.String(), "private DB diagnostic") || (test.code == "CREATE_ACCOUNT_OUTCOME_UNKNOWN" &&
				got.Message != "계정 생성 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.") {
				t.Fatal("HTTP error leaked a cause or changed the exact unknown-outcome message")
			}
		})
	}
}

func TestAccountPOSTUnknownIsNotReplacedByElapsedHandlerBudget(t *testing.T) {
	handler := New(func(ctx context.Context, _ owneradmission.Request, _ func() (command.Command, error)) (command.Result, error) {
		<-ctx.Done()
		return command.Result{}, errors.Join(command.ErrOutcomeUnknown, ctx.Err())
	}, 30*time.Millisecond)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, requestFor(validBody))
	readError(t, w, 503, "CREATE_ACCOUNT_OUTCOME_UNKNOWN", true)
}
