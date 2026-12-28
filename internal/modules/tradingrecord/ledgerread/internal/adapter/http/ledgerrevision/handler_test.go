package ledgerrevision

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ledgerrevision"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

const testID = "3f2a9c10-5b7e-4d21-9a44-0c1d2e3f4a5b"

func testRevision(number int64) query.Revision {
	return query.Revision{
		ID: testID, TradingBookID: "7", SourceImportSessionID: "9", RevisionNumber: number,
		Coverage:             query.Coverage{StartInclusive: time.Unix(1, 0), EndExclusive: time.Unix(3, 0)},
		NormalizerVersionSet: json.RawMessage(`{"n":"<&>"}`), ReconstructionVersionSet: json.RawMessage(`{}`),
		QualitySummary: json.RawMessage(`{"count":9007199254740995}`), PublishedAt: time.Unix(5, 6000),
	}
}

func testRequest(path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "https://localhost"+path, nil)
	r.Body = http.NoBody
	r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS12}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", "a.b.c")
	return r
}

func testHandler(t *testing.T, limit int, page query.Page, failure error) *Handler {
	t.Helper()
	h, err := New(Options{
		Timeout: time.Second, ListMaxInFlight: 1, ListMaxResponseBytes: limit,
		Get: func(_ context.Context, _ owneradmission.Request, decode func() (string, error)) (query.Revision, error) {
			if _, err := decode(); err != nil {
				return query.Revision{}, err
			}
			return testRevision(1), failure
		},
		List: func(_ context.Context, _ owneradmission.Request, decode func() (owneradmission.LedgerRevisionListQuery, error)) (query.Page, error) {
			if _, err := decode(); err != nil {
				return query.Page{}, err
			}
			return page, failure
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	return response
}

func TestListItemIsTheSingleResponseWithinTheExactBudget(t *testing.T) {
	page := query.Page{Items: []query.Revision{testRevision(2), testRevision(1)}, Size: 2, Total: 9007199254740995}
	const listPath, getPath = bookPrefix + "7" + listSuffix, revisionPrefix + testID
	single := serve(testHandler(t, 1, page, nil), testRequest(getPath))
	whole := serve(testHandler(t, 1<<20, page, nil), testRequest(listPath))
	size := whole.Body.Len()
	want := `{"items":[` + strings.Replace(single.Body.String(), `"revisionNumber":1`, `"revisionNumber":2`, 1) + "," +
		single.Body.String() + `],"page":0,"size":2,"total":9007199254740995}`
	if whole.Code != 200 || whole.Body.String() != want || whole.Header().Get("Content-Length") != strconv.Itoa(size) {
		t.Fatal(whole.Code, whole.Body.String())
	}
	if !bytes.Contains(single.Body.Bytes(), []byte(`"n":"<&>"`)) ||
		!bytes.Contains(single.Body.Bytes(), []byte(`"parentLedgerRevisionIds":[],"lineage":null,"createdAt":"1970-01-01T00:00:05.000006Z","publishedAt":"1970-01-01T00:00:05.000006Z"`)) {
		t.Fatal(single.Body.String())
	}

	if exact := serve(testHandler(t, size, page, nil), testRequest(listPath)); exact.Code != 200 {
		t.Fatal("the exact budget was refused", exact.Code)
	}
	over := serve(testHandler(t, size-1, page, nil), testRequest(listPath))
	if over.Code != 503 || !strings.Contains(over.Body.String(), "TRADING_REVIEW_UNAVAILABLE") {
		t.Fatal("a page over the budget was not refused", over.Code)
	}
	empty := query.Page{Items: []query.Revision{}, Page: 3, Size: 20, Total: 2}
	if got := serve(testHandler(t, 1<<10, empty, nil), testRequest(listPath)); got.Body.String() != `{"items":[],"page":3,"size":20,"total":2}` {
		t.Fatal(got.Body.String())
	}
	if got := serve(testHandler(t, 10, empty, nil), testRequest(listPath)); got.Code != 503 {
		t.Fatal("an empty page over the budget was not refused", got.Code)
	}
}

func TestReadsRefuseEverythingOutsideTheirContract(t *testing.T) {
	h := testHandler(t, 1<<20, query.Page{Items: []query.Revision{}, Size: 20}, nil)
	get, list := revisionPrefix+testID, bookPrefix+"7"+listSuffix
	for _, path := range []string{
		revisionPrefix + strings.ToUpper(testID), revisionPrefix + strings.ReplaceAll(testID, "-", ""), revisionPrefix + "1",
		revisionPrefix + "%33" + testID[1:], get + "?", get + "?page=0",
		bookPrefix + "07" + listSuffix, bookPrefix + "%37" + listSuffix, bookPrefix + "9223372036854775808" + listSuffix,
		list + "?", list + "?page=0&page=0", list + "?size=101", list + "?size=0", list + "?owner=1", list + "?page=2147483648",
	} {
		if got := serve(h, testRequest(path)); got.Code != 400 || !strings.Contains(got.Body.String(), "REQUEST_INVALID") {
			t.Errorf("%s = %d %s", path, got.Code, got.Body)
		}
	}
	for name, change := range map[string]func(*http.Request){
		"body":     func(r *http.Request) { r.Body, r.ContentLength = http.NoBody, 2 },
		"chunked":  func(r *http.Request) { r.TransferEncoding = []string{"chunked"} },
		"encoding": func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") },
		"trailer":  func(r *http.Request) { r.Header.Set("Trailer", "X") },
	} {
		for _, path := range []string{get, list} {
			r := testRequest(path)
			change(r)
			if got := serve(h, r); got.Code != 400 {
				t.Errorf("%s on %s = %d", name, path, got.Code)
			}
		}
	}
	for _, path := range []string{get, list} {
		r := testRequest(path)
		r.TLS = nil
		if got := serve(h, r); got.Code != 401 {
			t.Errorf("%s without TLS = %d", path, got.Code)
		}
	}
	for _, path := range []string{revisionPrefix, get + "/records", bookPrefix + listSuffix[1:], list + "/", bookPrefix + "7/imports"} {
		if h.Matches(testRequest(path)) {
			t.Errorf("%s was matched", path)
		}
	}
	if r := testRequest(get); true {
		r.Method = http.MethodHead
		if h.Matches(r) {
			t.Error("HEAD was matched")
		}
	}
}

func TestFailuresHaveTheirPublicStatusAndNoDetail(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{query.ErrNotFound, 404, "RESOURCE_NOT_FOUND"}, {query.ErrDeleted, 410, "RESOURCE_DELETED"},
		{query.ErrIntegrity, 500, "INTERNAL_ERROR"}, {errors.New("secret"), 500, "INTERNAL_ERROR"},
		{query.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"}, {owneradmission.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE"},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE"}, {owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED"},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED"}, {owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID"},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED"},
	} {
		for _, path := range []string{revisionPrefix + testID, bookPrefix + "7" + listSuffix} {
			got := serve(testHandler(t, 1<<20, query.Page{}, tc.err), testRequest(path))
			var body map[string]any
			if json.Unmarshal(got.Body.Bytes(), &body) != nil || got.Code != tc.status || len(body) != 4 || body["code"] != tc.code ||
				body["retryable"] != (tc.status >= 503) || strings.Contains(got.Body.String(), "secret") ||
				got.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%v = %d %s", tc.err, got.Code, got.Body)
			}
		}
	}
	page := query.Page{Items: []query.Revision{testRevision(1)}, Size: 20, Total: 1}
	if got := serve(testHandler(t, 1<<20, page, nil), testRequest(bookPrefix+"8"+listSuffix)); got.Code != 500 {
		t.Error("a Revision of another Book was shown", got.Code)
	}
	if got := serve(testHandler(t, 1<<20, page, nil), testRequest(revisionPrefix+"4"+testID[1:])); got.Code != 500 {
		t.Error("another Revision was shown", got.Code)
	}
}

type pausedWriter struct {
	*httptest.ResponseRecorder
	writing, release chan struct{}
}

func (w *pausedWriter) Write(data []byte) (int, error) {
	if w.writing != nil {
		close(w.writing)
		w.writing = nil
		<-w.release
	}
	return w.ResponseRecorder.Write(data)
}

func TestListKeepsItsSlotUntilTheResponseIsWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := testHandler(t, 1<<20, query.Page{Items: []query.Revision{}, Size: 20}, nil)
		path := bookPrefix + "7" + listSuffix
		writing := make(chan struct{})
		slow := &pausedWriter{httptest.NewRecorder(), writing, make(chan struct{})}
		done := make(chan struct{})
		go func() { h.ServeHTTP(slow, testRequest(path)); close(done) }()
		<-writing
		if got := serve(h, testRequest(path)); got.Code != 503 {
			t.Error("a second list started during the write", got.Code)
		}
		if got := serve(h, testRequest(revisionPrefix+testID)); got.Code != 200 {
			t.Error("the single read waited for a list slot", got.Code)
		}
		close(slow.release)
		<-done
		if got := serve(h, testRequest(path)); got.Code != 200 {
			t.Error("the slot was not freed", got.Code)
		}
	})
}
