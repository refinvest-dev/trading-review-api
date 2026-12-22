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

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const validatePath = "/internal/trading-review/v1/import-sessions/9007199254740993/validation"

type validateResult struct {
	status  int
	body    string
	cache   string
	command importvalidate.Command
	decoded bool
	calls   int
}

func serveValidate(t *testing.T, path, body string, mutate func(*http.Request), run func(importvalidate.Command) (query.SessionView, error)) validateResult {
	t.Helper()
	var result validateResult
	h := newValidate(func(_ context.Context, _ owneradmission.Request, decode func() (importvalidate.Command, error)) (query.SessionView, error) {
		result.calls++
		input, err := decode()
		if err != nil {
			return query.SessionView{}, err
		}
		result.command, result.decoded = input, true
		if run != nil {
			return run(input)
		}
		view := validProjection()
		view.Status = "VALIDATING"
		return view, nil
	}, time.Second)

	r := httptest.NewRequest(http.MethodPost, "https://go.invalid"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer example")
	r.Header.Set("X-RefInvest-User-Delegation", "fixture")
	r.Header.Set("Idempotency-Key", "validate-key")
	if mutate != nil {
		mutate(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	result.status, result.body, result.cache = w.Code, w.Body.String(), w.Header().Get("Cache-Control")
	return result
}

func TestValidateRoutingMatchesOnlyThePostValidationPath(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, validatePath, true},
		{http.MethodGet, validatePath, false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/9007199254740993", false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/9007199254740993/retry", false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions//validation", false},
		{http.MethodPost, "/internal/trading-review/v1/import-sessions/1/2/validation", false},
		{http.MethodPost, "/internal/trading-review/v1/books/1/validation", false},
	} {
		r := httptest.NewRequest(tc.method, "https://go.invalid"+tc.path, nil)
		if matchesValidate(r) != tc.want {
			t.Errorf("%s %s: matched=%v", tc.method, tc.path, !tc.want)
		}
	}
	// The Session GET and the validation POST never share a route.
	r := httptest.NewRequest(http.MethodGet, "https://go.invalid"+validatePath, nil)
	if matchesGet(r) {
		t.Fatal("the validation path was served as a Session read")
	}
}

func TestValidateAcceptsTheDocumentedBodiesAndPassesTheTargetText(t *testing.T) {
	object := `{"normalizer":{"adapterVersion":"A"},"reconstruction":{"x":"y"}}`
	for _, tc := range []struct {
		name, body, target string
	}{
		{"empty object", `{}`, ""},
		{"null target", `{"targetVersionSet":null}`, ""},
		{"explicit target", `{"targetVersionSet":` + object + `}`, object},
		{"explicit empty object is a target, not an omission", `{"targetVersionSet":{}}`, `{}`},
		{"spaced", "{ \"targetVersionSet\" :\n " + object + " }", object},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := serveValidate(t, validatePath, tc.body, nil, nil)
			if got.status != 202 || got.cache != "no-store" || !got.decoded || got.command.Target != tc.target ||
				got.command.SessionID != 9007199254740993 || got.command.Key != "validate-key" {
				t.Fatalf("%d %s %+v", got.status, got.body, got.command)
			}
			if got.command.OwnerID != 0 || got.command.MemberRevision != 0 {
				t.Fatal("the adapter must not choose the owner or the Member revision")
			}
			var view map[string]any
			if err := json.Unmarshal([]byte(got.body), &view); err != nil || view["status"] != "VALIDATING" {
				t.Fatalf("response body: %s", got.body)
			}
		})
	}
}

func TestValidateRejectsMalformedRequestsBeforeTheUseCase(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		mutate           func(*http.Request)
		status           int
		code             string
	}{
		{"unknown field", validatePath, `{"ownerId":"1"}`, nil, 400, "REQUEST_INVALID"},
		{"duplicate target", validatePath, `{"targetVersionSet":{},"targetVersionSet":{}}`, nil, 400, "REQUEST_INVALID"},
		{"empty body", validatePath, ``, nil, 400, "REQUEST_INVALID"},
		{"array body", validatePath, `[]`, nil, 400, "REQUEST_INVALID"},
		{"target string", validatePath, `{"targetVersionSet":"v1"}`, nil, 400, "REQUEST_INVALID"},
		{"target array", validatePath, `{"targetVersionSet":[]}`, nil, 400, "REQUEST_INVALID"},
		{"target number", validatePath, `{"targetVersionSet":1}`, nil, 400, "REQUEST_INVALID"},
		{"wrong content type", validatePath, `{}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 400, "REQUEST_INVALID"},
		{"missing key", validatePath, `{}`, func(r *http.Request) { r.Header.Del("Idempotency-Key") }, 400, "IDEMPOTENCY_KEY_INVALID"},
		{"bad key", validatePath, `{}`, func(r *http.Request) { r.Header.Set("Idempotency-Key", "bad key") }, 400, "IDEMPOTENCY_KEY_INVALID"},
		{"two keys", validatePath, `{}`, func(r *http.Request) { r.Header.Add("Idempotency-Key", "second") }, 400, "IDEMPOTENCY_KEY_INVALID"},
		{"query", validatePath + "?x=1", `{}`, nil, 400, "REQUEST_INVALID"},
		{"empty query", validatePath + "?", `{}`, nil, 400, "REQUEST_INVALID"},
		{"noncanonical id", strings.Replace(validatePath, "9007", "09007", 1), `{}`, nil, 400, "REQUEST_INVALID"},
		{"escaped id", strings.Replace(validatePath, "9007", "%39007", 1), `{}`, nil, 400, "REQUEST_INVALID"},
		{"zero id", strings.Replace(validatePath, "9007199254740993", "0", 1), `{}`, nil, 400, "REQUEST_INVALID"},
		{"over the byte limit", validatePath, `{"targetVersionSet":{}}` + strings.Repeat(" ", maxValidateBodyBytes), nil, 400, "REQUEST_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := serveValidate(t, tc.path, tc.body, tc.mutate, nil)
			if got.status != tc.status || !strings.Contains(got.body, tc.code) || got.cache != "no-store" || got.decoded {
				t.Fatalf("%d %s decoded=%v", got.status, got.body, got.decoded)
			}
		})
	}
}

func TestValidateBodyAtTheLimitIsRead(t *testing.T) {
	body := `{}` + strings.Repeat(" ", maxValidateBodyBytes-2)
	if got := serveValidate(t, validatePath, body, nil, nil); got.status != 202 {
		t.Fatalf("%d %s", got.status, got.body)
	}
}

func TestValidateErrorsMapToTheAdr099Table(t *testing.T) {
	for _, tc := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{importvalidate.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{importvalidate.ErrRequestInvalid, 400, "REQUEST_INVALID", false},
		{importvalidate.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{importvalidate.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{importvalidate.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{importvalidate.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{importvalidate.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false},
		{importvalidate.ErrRoleConflict, 409, "ARTIFACT_ROLE_CONFLICT", false},
		{importvalidate.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{importvalidate.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{importvalidate.ErrArtifactDeleted, 410, "SOURCE_ARTIFACT_DELETED", false},
		{importvalidate.ErrArtifactExpired, 410, "SOURCE_ARTIFACT_EXPIRED", false},
		{importvalidate.ErrMissingArtifact, 422, "MISSING_REQUIRED_ARTIFACT", false},
		{importvalidate.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
		{importvalidate.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{errors.New("unexpected"), 500, "INTERNAL_ERROR", false},
		{importvalidate.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{importvalidate.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{importvalidate.ErrOutcomeUnknown, 503, "VALIDATE_IMPORT_SESSION_OUTCOME_UNKNOWN", true},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{command.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
	} {
		t.Run(tc.code+"/"+tc.err.Error(), func(t *testing.T) {
			got := serveValidate(t, validatePath, `{}`, nil, func(importvalidate.Command) (query.SessionView, error) {
				return query.SessionView{}, tc.err
			})
			var body struct {
				Code      string `json:"code"`
				Retryable bool   `json:"retryable"`
			}
			if err := json.Unmarshal([]byte(got.body), &body); err != nil {
				t.Fatal(got.body)
			}
			if got.status != tc.status || body.Code != tc.code || body.Retryable != tc.retryable || got.cache != "no-store" {
				t.Fatalf("%d %s", got.status, got.body)
			}
		})
	}
}

func TestValidateRefusesAMismatchedSessionAndInvalidProjection(t *testing.T) {
	got := serveValidate(t, validatePath, `{}`, nil, func(importvalidate.Command) (query.SessionView, error) {
		view := validProjection()
		view.ID = "9007199254740994"
		return view, nil
	})
	if got.status != 500 || strings.Contains(got.body, "9007199254740994") {
		t.Fatalf("a Session other than the requested one was returned: %d %s", got.status, got.body)
	}

	got = serveValidate(t, validatePath, `{}`, nil, func(importvalidate.Command) (query.SessionView, error) {
		view := validProjection()
		view.Status = "UNKNOWN"
		return view, nil
	})
	if got.status != 500 {
		t.Fatalf("an unknown status was projected: %d %s", got.status, got.body)
	}
}

func TestValidateKeepsOutcomeUnknownWhenTheDeadlinePasses(t *testing.T) {
	h := newValidate(func(ctx context.Context, _ owneradmission.Request, decode func() (importvalidate.Command, error)) (query.SessionView, error) {
		if _, err := decode(); err != nil {
			return query.SessionView{}, err
		}
		<-ctx.Done()
		return query.SessionView{}, importvalidate.ErrOutcomeUnknown
	}, 30*time.Millisecond)
	r := httptest.NewRequest(http.MethodPost, "https://go.invalid"+validatePath, strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer example")
	r.Header.Set("X-RefInvest-User-Delegation", "fixture")
	r.Header.Set("Idempotency-Key", "validate-key")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "VALIDATE_IMPORT_SESSION_OUTCOME_UNKNOWN") {
		t.Fatalf("a commit answer lost to the deadline must stay unknown: %d %s", w.Code, w.Body.String())
	}
}

func TestValidateRequiresTLSAndCredentials(t *testing.T) {
	got := serveValidate(t, validatePath, `{}`, func(r *http.Request) { r.TLS = nil }, nil)
	if got.status != 401 || got.calls != 0 {
		t.Fatalf("plain HTTP reached the Use Case: %d %s", got.status, got.body)
	}
	got = serveValidate(t, validatePath, `{}`, func(r *http.Request) { r.Header.Del("Authorization") }, nil)
	if got.calls != 0 || got.status < 400 {
		t.Fatalf("missing service credential reached the Use Case: %d %s", got.status, got.body)
	}
}
