package importsession

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importretry"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const retryPath = "/internal/trading-review/v1/import-sessions/9007199254740993/retry"

type retryResult struct {
	status  int
	body    string
	cache   string
	command *importretry.Command
}

func serveRetry(t *testing.T, path, body string, mutate func(*http.Request), run func() (query.SessionView, error)) retryResult {
	t.Helper()
	var result retryResult
	h := newRetry(func(_ context.Context, _ owneradmission.Request, decode func() (importretry.Command, error)) (query.SessionView, error) {
		input, err := decode()
		if err != nil {
			return query.SessionView{}, err
		}
		result.command = &input
		if run != nil {
			return run()
		}
		view := validProjection()
		view.Status = "VALIDATING"
		return view, nil
	}, time.Second)

	r := httptest.NewRequest(http.MethodPost, "https://go.invalid"+path, strings.NewReader(body))
	if body == "" {
		r.Body = http.NoBody // what the server gives a request without a body
	}
	r.Header.Set("Authorization", "Bearer example")
	r.Header.Set("X-RefInvest-User-Delegation", "fixture")
	r.Header.Set("Idempotency-Key", "retry-key")
	if mutate != nil {
		mutate(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	result.status, result.body, result.cache = w.Code, w.Body.String(), w.Header().Get("Cache-Control")
	return result
}

func TestRetryRoutingMatchesOnlyThePostRetryPath(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, retryPath, true},
		{http.MethodGet, retryPath, false},
		{http.MethodPost, validatePath, false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/9007199254740993", false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions//retry", false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/1/2/retry", false},
		{http.MethodPost, "/internal/trading-review/v1/books/1/retry", false},
	} {
		if got := matchesRetry(httptest.NewRequest(tc.method, "https://go.invalid"+tc.path, nil)); got != tc.want {
			t.Errorf("%s %s: matched=%v", tc.method, tc.path, got)
		}
	}
}

func TestRetryPassesOnlyThePathAndTheKey(t *testing.T) {
	got := serveRetry(t, retryPath, "", nil, nil)
	if got.status != 202 || got.cache != "no-store" || got.command == nil ||
		*got.command != (importretry.Command{SessionID: 9007199254740993, Key: "retry-key"}) {
		t.Fatalf("%d %s %+v", got.status, got.body, got.command)
	}
	var view map[string]any
	if json.Unmarshal([]byte(got.body), &view) != nil || view["status"] != "VALIDATING" {
		t.Fatal(got.body)
	}
}

func TestRetryRejectsMalformedRequestsBeforeTheUseCase(t *testing.T) {
	for name, tc := range map[string]struct {
		path, body string
		mutate     func(*http.Request)
		code       string
	}{
		"empty object":     {retryPath, `{}`, nil, "REQUEST_INVALID"},
		"chunked body":     {retryPath, "", func(r *http.Request) { r.ContentLength = -1; r.TransferEncoding = []string{"chunked"} }, "REQUEST_INVALID"},
		"trailer":          {retryPath, "", func(r *http.Request) { r.Header.Set("Trailer", "X-A") }, "REQUEST_INVALID"},
		"query":            {retryPath + "?x=1", "", nil, "REQUEST_INVALID"},
		"empty query":      {retryPath + "?", "", nil, "REQUEST_INVALID"},
		"noncanonical id":  {strings.Replace(retryPath, "9007", "09007", 1), "", nil, "REQUEST_INVALID"},
		"escaped id":       {strings.Replace(retryPath, "9007", "%39007", 1), "", nil, "REQUEST_INVALID"},
		"zero id":          {strings.Replace(retryPath, "9007199254740993", "0", 1), "", nil, "REQUEST_INVALID"},
		"over int64":       {strings.Replace(retryPath, "9007199254740993", "9223372036854775808", 1), "", nil, "REQUEST_INVALID"},
		"missing key":      {retryPath, "", func(r *http.Request) { r.Header.Del("Idempotency-Key") }, "IDEMPOTENCY_KEY_INVALID"},
		"bad key":          {retryPath, "", func(r *http.Request) { r.Header.Set("Idempotency-Key", "bad key") }, "IDEMPOTENCY_KEY_INVALID"},
		"two keys":         {retryPath, "", func(r *http.Request) { r.Header.Add("Idempotency-Key", "second") }, "IDEMPOTENCY_KEY_INVALID"},
		"key of 129 bytes": {retryPath, "", func(r *http.Request) { r.Header.Set("Idempotency-Key", strings.Repeat("k", 129)) }, "IDEMPOTENCY_KEY_INVALID"},
	} {
		t.Run(name, func(t *testing.T) {
			got := serveRetry(t, tc.path, tc.body, tc.mutate, nil)
			if got.status != 400 || !strings.Contains(got.body, tc.code) || got.cache != "no-store" || got.command != nil {
				t.Fatalf("%d %s %+v", got.status, got.body, got.command)
			}
		})
	}
}

func TestRetryErrorsMapToTheAdr110Table(t *testing.T) {
	const general = "요청을 처리할 수 없습니다."
	for _, tc := range []struct {
		err       error
		status    int
		code      string
		retryable bool
		message   string
		action    string
	}{
		{importretry.ErrInvalidArgument, 400, "REQUEST_INVALID", false, general, ""},
		{importretry.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false, general, ""},
		{importretry.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false, general, ""},
		{importretry.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false, general, ""},
		{importretry.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false, general, ""},
		{importretry.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false, general, ""},
		{importretry.ErrIdentityConflict, 409, "ARTIFACT_IDENTITY_CONFLICT", false, general, ""},
		{importretry.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true, general, ""},
		{importretry.ErrDeleted, 410, "RESOURCE_DELETED", false, "삭제된 자료입니다.", "NONE"},
		{importretry.ErrArtifactDeleted, 410, "SOURCE_ARTIFACT_DELETED", false, "원본을 다시 업로드해 주세요.", "REUPLOAD_REQUIRED"},
		{importretry.ErrArtifactExpired, 410, "SOURCE_ARTIFACT_EXPIRED", false, "원본을 다시 업로드해 주세요.", "REUPLOAD_REQUIRED"},
		{importretry.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false, general, ""},
		{importretry.ErrIntegrity, 500, "INTERNAL_ERROR", false, general, ""},
		{errors.New("unexpected"), 500, "INTERNAL_ERROR", false, general, ""},
		{importretry.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true, general, ""},
		{importretry.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true, general, ""},
		{importretry.ErrOutcomeUnknown, 503, "RETRY_IMPORT_SESSION_OUTCOME_UNKNOWN", true,
			"ImportSession 재시도 접수 결과를 확인할 수 없습니다. 같은 키로 다시 시도해 주세요.", ""},
	} {
		t.Run(tc.code+"/"+tc.err.Error(), func(t *testing.T) {
			before := time.Now().Add(-time.Second)
			got := serveRetry(t, retryPath, "", nil, func() (query.SessionView, error) { return query.SessionView{}, tc.err })
			var body map[string]any
			if err := json.Unmarshal([]byte(got.body), &body); err != nil {
				t.Fatal(got.body)
			}
			if got.status != tc.status || body["code"] != tc.code || body["retryable"] != tc.retryable || body["message"] != tc.message ||
				body["traceId"] == "" || got.cache != "no-store" {
				t.Fatalf("%d %s", got.status, got.body)
			}
			if tc.action == "" {
				if len(body) != 4 {
					t.Fatalf("only a 410 carries an action: %s", got.body)
				}
				return
			}
			at, err := time.Parse(time.RFC3339, body["occurredAt"].(string))
			if err != nil || at.Before(before) || at.After(time.Now().Add(time.Second)) || body["userAction"] != tc.action || len(body) != 6 {
				t.Fatalf("410 body: %s", got.body)
			}
		})
	}
}

func TestRetryRefusesASessionOtherThanTheRequestedOne(t *testing.T) {
	got := serveRetry(t, retryPath, "", nil, func() (query.SessionView, error) {
		view := validProjection()
		view.ID = "9007199254740994"
		return view, nil
	})
	if got.status != 500 || strings.Contains(got.body, "9007199254740994") {
		t.Fatalf("%d %s", got.status, got.body)
	}
}

func TestRetryKeepsOutcomeUnknownWhenTheDeadlinePasses(t *testing.T) {
	h := newRetry(func(ctx context.Context, _ owneradmission.Request, _ func() (importretry.Command, error)) (query.SessionView, error) {
		<-ctx.Done()
		return query.SessionView{}, importretry.ErrOutcomeUnknown
	}, 30*time.Millisecond)
	r := httptest.NewRequest(http.MethodPost, "https://go.invalid"+retryPath, nil)
	r.Header.Set("Authorization", "Bearer example")
	r.Header.Set("X-RefInvest-User-Delegation", "fixture")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "RETRY_IMPORT_SESSION_OUTCOME_UNKNOWN") {
		t.Fatalf("a commit answer lost to the deadline must stay unknown: %d %s", w.Code, w.Body.String())
	}
}

func TestRetryRequiresTLSAndCredentials(t *testing.T) {
	for name, mutate := range map[string]func(*http.Request){
		"TLS":        func(r *http.Request) { r.TLS = nil },
		"service":    func(r *http.Request) { r.Header.Del("Authorization") },
		"delegation": func(r *http.Request) { r.Header.Del("X-RefInvest-User-Delegation") },
	} {
		if got := serveRetry(t, retryPath, "", mutate, nil); got.command != nil || got.status != 401 {
			t.Fatalf("%s: %d %s", name, got.status, got.body)
		}
	}
}
