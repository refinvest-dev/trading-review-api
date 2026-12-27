package ownerhttp_test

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

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/resultquery"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/runquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/ownerhttp"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const (
	admitPath = "/internal/trading-review/v1/ledger-revisions/revision/analyses"
	getPath   = "/internal/trading-review/v1/analysis-runs/7"
	listPath  = "/internal/trading-review/v1/books/9/analysis-runs"

	reviewPath = getPath + "/review"
	metricPath = getPath + "/metrics/" + holdingMetric
	unitsPath  = getPath + "/review-units"
	unitPath   = unitsPath + "/unit"
	pairsPath  = getPath + "/metrics/" + exposureMetric + "/pairs"

	evidencePath = unitPath + "/evidence"

	holdingMetric  = "WIN_LOSS_HOLDING_DURATION_DIFFERENCE"
	exposureMetric = "INITIAL_EXPOSURE_CHANGE_AFTER_LOSS"
)

func allow(ctx context.Context, _ owneradmission.Request, run func(context.Context, owneradmission.Member) error) error {
	return run(ctx, owneradmission.Member{ID: "3", Revision: 1})
}

func run() contract.Run {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return contract.Run{
		ID: 7, BookID: 9, RevisionID: "revision", Status: "PENDING", ProgressStage: "QUEUED",
		VersionSet: []byte(`{}`), AnalysisConfig: []byte(`{}`), AnalysisConfigHash: "hash",
		QualityStatus: "ACCEPTABLE", CreatedAt: at, UpdatedAt: at,
	}
}

// options serves all operations over use cases that answer one stored Run.
func options() ownerhttp.Options {
	return ownerhttp.Options{
		Timeout: time.Second,
		Access: owneradmission.AnalysisAccess{
			Admit: allow, GetRun: allow, ListRuns: allow, GetReview: allow, GetMetric: allow,
			ListUnits: allow, GetUnit: allow, GetUnitEvidence: allow, ListPairs: allow,
		},
		Admit: func(context.Context, contract.Command) (contract.Run, error) { return run(), nil },
		Get:   func(context.Context, query.GetQuery) (contract.Run, error) { return run(), nil },
		List: func(_ context.Context, q query.ListQuery) (query.Page, error) {
			return query.Page{Items: []contract.Run{run()}, Page: q.Page, Size: q.Size, Total: 1}, nil
		},
		GetReview: func(context.Context, resultquery.ReviewQuery) (resultquery.Review, error) { return review(), nil },
		GetMetric: func(_ context.Context, q resultquery.MetricQuery) (resultquery.Metric, error) {
			return metric(q.MetricID), nil
		},
		ListUnits: func(_ context.Context, q resultquery.UnitsQuery) (resultquery.UnitPage, error) {
			return resultquery.UnitPage{
				RunID: 7, Items: []resultquery.Unit{unit("unit")}, Page: q.Page, Size: q.Size, Total: 1,
			}, nil
		},
		GetUnit: func(_ context.Context, q resultquery.UnitQuery) (resultquery.Unit, error) {
			return unit(q.UnitID), nil
		},
		GetUnitEvidence: func(_ context.Context, q resultquery.EvidenceQuery) (resultquery.EvidencePage, error) {
			return evidence(q), nil
		},
		ListPairs: func(_ context.Context, q resultquery.PairsQuery) (resultquery.PairPage, error) {
			return resultquery.PairPage{
				RunID: 7, Items: []resultquery.Pair{pair()}, Page: q.Page, Size: q.Size, Total: 1,
			}, nil
		},
	}
}

// only leaves an adapter without operations, for a test to add its own.
func only(o *ownerhttp.Options) {
	*o = ownerhttp.Options{Timeout: o.Timeout, Access: o.Access}
}

func request(method, path string) *http.Request {
	var r *http.Request
	if method == http.MethodPost {
		r = httptest.NewRequest(method, path, strings.NewReader(`{"analysisConfig":{}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "key")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13}
	r.Header.Set("Authorization", "Bearer credential")
	r.Header.Set("X-RefInvest-User-Delegation", "delegation")
	return r
}

// deadlineRecorder lets the body read deadline be set, which httptest.ResponseRecorder does not.
type deadlineRecorder struct{ *httptest.ResponseRecorder }

func (deadlineRecorder) SetReadDeadline(time.Time) error { return nil }

func serve(t *testing.T, o ownerhttp.Options, r *http.Request) (int, map[string]any) {
	t.Helper()
	handler, err := ownerhttp.New(o)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(deadlineRecorder{recorder}, r)
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("cacheable response", recorder.Code)
	}
	var body map[string]any
	if recorder.Body.Len() != 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return recorder.Code, body
}

func mustFail(t *testing.T, o ownerhttp.Options, r *http.Request, status int, code string, retryable bool) {
	t.Helper()
	got, body := serve(t, o, r)
	if got != status || len(body) != 4 || body["code"] != code || body["retryable"] != retryable {
		t.Fatalf("%s %s = %d %v, want %d %s %v", r.Method, r.URL.Path, got, body, status, code, retryable)
	}
}

func TestUseCaseRefusalsFollowTheErrorTable(t *testing.T) {
	for _, c := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{contract.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{contract.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{contract.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{contract.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{contract.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{contract.ErrPayloadConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{contract.ErrStateConflict, 409, "RESOURCE_STATE_CONFLICT", false},
		{contract.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{contract.ErrInputUnavailable, 422, "ANALYTICS_INPUT_UNAVAILABLE", false},
		{contract.TooManyTrades{Count: 9000, Limit: 5000}, 422, "ANALYSIS_TRADE_COUNT_EXCEEDED", false},
		{contract.ErrVersionUnavailable, 422, "VERSION_UNAVAILABLE", false},
		{contract.ErrInvalidConfig, 422, "INVALID_ANALYSIS_CONFIG", false},
		{contract.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{errors.New("raw detail"), 500, "INTERNAL_ERROR", false},
		{contract.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{contract.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{contract.ErrOutcomeUnknown, 503, "RUN_TRADING_ANALYSIS_OUTCOME_UNKNOWN", true},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
	} {
		o := options()
		o.Admit = func(context.Context, contract.Command) (contract.Run, error) { return contract.Run{}, c.err }
		mustFail(t, o, request(http.MethodPost, admitPath), c.status, c.code, c.retryable)
	}

	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND"},
		{query.ErrDeleted, 410, "RESOURCE_DELETED"},
		{query.ErrIntegrity, 500, "INTERNAL_ERROR"},
		{query.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
	} {
		o := options()
		o.Get = func(context.Context, query.GetQuery) (contract.Run, error) { return contract.Run{}, c.err }
		o.List = func(context.Context, query.ListQuery) (query.Page, error) { return query.Page{}, c.err }
		mustFail(t, o, request(http.MethodGet, getPath), c.status, c.code, c.status == 503)
		mustFail(t, o, request(http.MethodGet, listPath), c.status, c.code, c.status == 503)
	}
}

// Two errors have their own message in ADR-102 and one, which states two numbers, in ADR-107.
func TestFixedErrorMessages(t *testing.T) {
	for want, cause := range map[string]error{
		"이 거래 원장 버전에는 분석 입력 근거가 없습니다.":                 contract.ErrInputUnavailable,
		"분석 접수 결과를 확인할 수 없습니다. 같은 키와 입력으로 다시 시도해 주세요.": contract.ErrOutcomeUnknown,
		"분석 기간의 거래가 9000건으로 한도 5000건을 넘습니다. 기간을 줄여 다시 요청하세요.": contract.TooManyTrades{
			Count: 9000, Limit: 5000},
		"요청을 처리할 수 없습니다.": contract.ErrNotFound,
	} {
		o := options()
		o.Admit = func(context.Context, contract.Command) (contract.Run, error) { return contract.Run{}, cause }
		if _, body := serve(t, o, request(http.MethodPost, admitPath)); body["message"] != want {
			t.Fatal(body)
		}
	}
}

// A commit that may have happened is told even when the request ended meanwhile.
func TestUnknownOutcomeSurvivesTheEndOfTheRequest(t *testing.T) {
	for name, end := range map[string]func(context.CancelFunc) time.Duration{
		"deadline":     func(context.CancelFunc) time.Duration { return 20 * time.Millisecond },
		"cancellation": func(context.CancelFunc) time.Duration { return time.Minute },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o := options()
			o.Timeout = end(cancel)
			o.Access.Admit = func(ctx context.Context, q owneradmission.Request,
				fn func(context.Context, owneradmission.Member) error) error {
				_ = allow(ctx, q, fn)
				return ctx.Err()
			}
			o.Admit = func(ctx context.Context, _ contract.Command) (contract.Run, error) {
				if name == "cancellation" {
					cancel()
				}
				<-ctx.Done()
				return contract.Run{}, contract.ErrOutcomeUnknown
			}
			mustFail(t, o, request(http.MethodPost, admitPath).WithContext(ctx),
				503, "RUN_TRADING_ANALYSIS_OUTCOME_UNKNOWN", true)
		})
	}
}

func TestTransportAndAdmissionComeBeforeTheUseCase(t *testing.T) {
	o := options()
	only(&o)
	o.Get = func(context.Context, query.GetQuery) (contract.Run, error) {
		t.Fatal("use case reached")
		return contract.Run{}, nil
	}

	plain := request(http.MethodGet, getPath)
	plain.TLS = nil
	mustFail(t, o, plain, 401, "SERVICE_AUTHENTICATION_FAILED", false)
	anonymous := request(http.MethodGet, getPath)
	anonymous.Header.Del("Authorization")
	mustFail(t, o, anonymous, 401, "SERVICE_AUTHENTICATION_FAILED", false)
	undelegated := request(http.MethodGet, getPath)
	undelegated.Header.Del("X-RefInvest-User-Delegation")
	mustFail(t, o, undelegated, 401, "USER_DELEGATION_INVALID", false)

	for kind, want := range map[error]struct {
		status int
		code   string
	}{
		owneradmission.ErrService:              {401, "SERVICE_AUTHENTICATION_FAILED"},
		owneradmission.ErrDelegation:           {401, "USER_DELEGATION_INVALID"},
		owneradmission.ErrForbidden:            {403, "CALLER_NOT_ALLOWED"},
		owneradmission.ErrMemberDenied:         {403, "MEMBER_ACCESS_DENIED"},
		owneradmission.ErrAuthorityUnavailable: {503, "AUTHORITY_UNAVAILABLE"},
		owneradmission.ErrUnavailable:          {503, "TRADING_REVIEW_UNAVAILABLE"},
	} {
		o.Access.GetRun = func(context.Context, owneradmission.Request,
			func(context.Context, owneradmission.Member) error) error {
			return kind
		}
		mustFail(t, o, request(http.MethodGet, getPath), want.status, want.code, want.status == 503)
	}

	// An operation that was not given is not a route.
	for _, r := range []*http.Request{
		request(http.MethodPost, admitPath), request(http.MethodGet, listPath),
		request(http.MethodGet, reviewPath), request(http.MethodGet, metricPath),
		request(http.MethodGet, unitsPath), request(http.MethodGet, unitPath),
	} {
		if status, body := serve(t, o, r); status != 404 || body != nil {
			t.Fatal("disabled operation", r.URL.Path, status, body)
		}
	}
}

func TestResponsesOutsideThePublicSchemaAreNotSent(t *testing.T) {
	completed := run().CreatedAt
	for name, change := range map[string]func(*contract.Run){
		"another Run":              func(r *contract.Run) { r.ID = 8 },
		"status":                   func(r *contract.Run) { r.Status = "CANCELLED" },
		"completed with no result": func(r *contract.Run) { r.Status, r.CompletedAt = "COMPLETED", &completed },
		"pending with an end":      func(r *contract.Run) { r.CompletedAt = &completed },
		"failed with no failure":   func(r *contract.Run) { r.Status, r.CompletedAt = "FAILED", &completed },
		"private code": func(r *contract.Run) {
			r.Status, r.CompletedAt, r.Failure = "FAILED", &completed, &contract.Failure{Code: "PRIVATE"}
		},
		"version set":           func(r *contract.Run) { r.VersionSet = nil },
		"completed with no end": func(r *contract.Run) { *r = completedRun(); r.CompletedAt = nil },
		"completed with a failure": func(r *contract.Run) {
			*r = completedRun()
			r.Failure = &contract.Failure{Code: "RETRY_EXHAUSTED"}
		},
		"result ID":     func(r *contract.Run) { *r = completedRun(); r.Result.ID = 0 },
		"result hash":   func(r *contract.Run) { *r = completedRun(); r.Result.ResultHash = strings.Repeat("A", 64) },
		"evidence hash": func(r *contract.Run) { *r = completedRun(); r.Result.EvidenceHash = "" },
		"running with a result": func(r *contract.Run) {
			*r = completedRun()
			r.Status, r.CompletedAt = "RUNNING", nil
		},
		"failed with a result": func(r *contract.Run) {
			*r = completedRun()
			r.Status, r.Failure = "FAILED", &contract.Failure{Code: "RETRY_EXHAUSTED"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			stored := run()
			change(&stored)
			o := options()
			o.Get = func(context.Context, query.GetQuery) (contract.Run, error) { return stored, nil }
			mustFail(t, o, request(http.MethodGet, getPath), 500, "INTERNAL_ERROR", false)
		})
	}

	older, newer := run(), run()
	newer.ID, newer.CreatedAt = 8, newer.CreatedAt.Add(time.Second)
	elsewhere := run()
	elsewhere.BookID = 10
	for name, page := range map[string]query.Page{
		"order":        {Items: []contract.Run{older, newer}, Size: 20, Total: 2},
		"another Book": {Items: []contract.Run{elsewhere}, Size: 20, Total: 1},
		"short":        {Items: []contract.Run{older}, Size: 20, Total: 2},
		"null items":   {Size: 20},
		"page":         {Items: []contract.Run{older}, Page: 1, Size: 20, Total: 1},
	} {
		t.Run("list "+name, func(t *testing.T) {
			o := options()
			o.List = func(context.Context, query.ListQuery) (query.Page, error) { return page, nil }
			mustFail(t, o, request(http.MethodGet, listPath), 500, "INTERNAL_ERROR", false)
		})
	}
}

// A Run the Worker closed because an input file is over the limit is served with its code (ADR-105 C3).
func TestAnOversizedInputFailureIsServed(t *testing.T) {
	stored := run()
	completed := stored.CreatedAt
	stored.Status, stored.ProgressStage, stored.CompletedAt = "FAILED", "TERMINAL", &completed
	stored.Failure = &contract.Failure{Code: "ANALYTICS_INPUT_TOO_LARGE"}
	o := options()
	o.Get = func(context.Context, query.GetQuery) (contract.Run, error) { return stored, nil }

	status, body := serve(t, o, request(http.MethodGet, getPath))
	failure, _ := body["failure"].(map[string]any)
	if status != http.StatusOK || failure["code"] != "ANALYTICS_INPUT_TOO_LARGE" || failure["retryable"] != false {
		t.Fatalf("get = %d %v", status, body)
	}
}

func completedRun() contract.Run {
	stored := run()
	completed := stored.CreatedAt
	stored.Status, stored.ProgressStage, stored.CompletedAt = "COMPLETED", "TERMINAL", &completed
	// The ID is one a JavaScript number cannot carry.
	stored.Result = &contract.Result{
		ID: 9007199254740993, ResultHash: strings.Repeat("a", 64), EvidenceHash: strings.Repeat("b", 64),
	}

	return stored
}

// The three operations serve a COMPLETED Run in the same form (ADR-102 returns an existing Run as it is).
func TestACompletedRunIsServedWithItsResult(t *testing.T) {
	o := options()
	o.Admit = func(context.Context, contract.Command) (contract.Run, error) { return completedRun(), nil }
	o.Get = func(context.Context, query.GetQuery) (contract.Run, error) { return completedRun(), nil }
	o.List = func(_ context.Context, q query.ListQuery) (query.Page, error) {
		return query.Page{Items: []contract.Run{completedRun()}, Page: q.Page, Size: q.Size, Total: 1}, nil
	}

	for _, r := range []*http.Request{
		request(http.MethodPost, admitPath), request(http.MethodGet, getPath), request(http.MethodGet, listPath),
	} {
		_, body := serve(t, o, r)
		if items, listed := body["items"].([]any); listed {
			body = items[0].(map[string]any)
		}
		if body["status"] != "COMPLETED" || body["resultId"] != "9007199254740993" ||
			body["resultHash"] != strings.Repeat("a", 64) || body["evidenceHash"] != strings.Repeat("b", 64) ||
			body["completedAt"] != "2026-01-02T03:04:05Z" || body["failure"] != nil || len(body) != 15 {
			t.Fatal(r.Method, r.URL.Path, body)
		}
	}
}

func TestEachOperationNeedsItsAdmission(t *testing.T) {
	for name, change := range map[string]func(*ownerhttp.Options){
		"timeout":      func(o *ownerhttp.Options) { o.Timeout = 0 },
		"no operation": only,
		"review":       func(o *ownerhttp.Options) { o.Access.GetReview = nil },
		"metric":       func(o *ownerhttp.Options) { o.Access.GetMetric = nil },
		"units":        func(o *ownerhttp.Options) { o.Access.ListUnits = nil },
		"unit":         func(o *ownerhttp.Options) { o.Access.GetUnit = nil },
		"pairs":        func(o *ownerhttp.Options) { o.Access.ListPairs = nil },
		"evidence":     func(o *ownerhttp.Options) { o.Access.GetUnitEvidence = nil },
		"admit":        func(o *ownerhttp.Options) { o.Access.Admit = nil },
		"get":          func(o *ownerhttp.Options) { o.Access.GetRun = nil },
		"list":         func(o *ownerhttp.Options) { o.Access.ListRuns = nil },
	} {
		o := options()
		change(&o)
		if _, err := ownerhttp.New(o); !errors.Is(err, owneradmission.ErrConfig) {
			t.Fatal(name, err)
		}
	}
}
