package importcreate_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func importListRequest(t *testing.T, base, book, query, token string, body io.Reader) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, base+"/internal/trading-review/v1/books/"+book+"/imports"+query, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Traceparent", importTrace)
	r.Header.Set("Baggage", "discard=1")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	return r
}

func importListServer(
	t *testing.T, pool *pgxpool.Pool, runner *database.Runner, options tradingrecord.OwnerQueryAdmissionOptions, limit int,
) *httptest.Server {
	t.Helper()
	module, err := tradingrecord.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewImportSessionListHTTP(runner, options, limit)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(func() { server.Close(); close() })
	return server
}

func TestImportSessionListHTTPAuthorityAndProjection(t *testing.T) {
	h := admissionSetup(t)
	h.seedSessionList(t, 2)
	if _, err := h.pool.Exec(h.ctx, publishListSession); err != nil {
		t.Fatal(err)
	}
	id := newImportHTTPIdentity(t)
	options := id.options
	options.Callers[0].CreateImportAllowed = false
	options.Callers[0].ListImportSessionsAllowed = true

	var reads atomic.Int32
	settings := h.pool.Config()
	settings.ConnConfig.Tracer = importQueryStart(func(data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "visible AS NOT MATERIALIZED") {
			reads.Add(1)
		}
	})
	pool, err := pgxpool.NewWithConfig(h.ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("list cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	server := importListServer(t, pool, runner, options, 4<<20)
	book := request().BookID
	listToken := id.sign(importAudience, importListScope)
	read := func(book, rawQuery, token string, body io.Reader, status int, code string) map[string]any {
		t.Helper()
		return sessionResponseAt(t, server.Client(), importListRequest(t, server.URL, book, rawQuery, token, body), status, code)
	}

	for _, scope := range []string{importScope, importGetScope, "trading-review:import:read"} {
		read(book, "", id.sign(importAudience, scope), nil, 401, "USER_DELEGATION_INVALID")
	}
	if id.calls.Load() != 0 || reads.Load() != 0 {
		t.Fatal("cross-profile token reached authority or DB")
	}
	id.wrongScope.Store(true)
	read(book, "", listToken, nil, 503, "AUTHORITY_UNAVAILABLE")
	id.wrongScope.Store(false)
	id.denied.Store(true)
	read(book, "", listToken, nil, 403, "MEMBER_ACCESS_DENIED")
	id.denied.Store(false)

	for _, invalid := range []string{"?", "?size=", "?page=01", "?page=%2B1", "?page=%FF", "?%FF=1", "?page=%ZZ",
		"?size=101", "?size=0", "?page=2147483648", "?page=0&%70age=0", "?size=1&", "?owner=1", "?page=%2531"} {
		read(book, invalid, listToken, nil, 400, "REQUEST_INVALID")
	}
	for _, invalid := range []string{"01", "%31", "9223372036854775808", "1%2f2"} {
		read(invalid, "", listToken, nil, 400, "REQUEST_INVALID")
	}
	read(book, "", listToken, strings.NewReader("{}"), 400, "REQUEST_INVALID")
	compressed := importListRequest(t, server.URL, book, "", listToken, nil)
	compressed.Header.Set("Content-Encoding", "gzip")
	sessionResponseAt(t, server.Client(), compressed, 400, "REQUEST_INVALID")
	chunked := importListRequest(t, server.URL, book, "", listToken, io.NopCloser(strings.NewReader("{}")))
	chunked.TransferEncoding = []string{"chunked"}
	chunked.Trailer = http.Header{"X-Test-Trailer": {"present"}}
	sessionResponseAt(t, server.Client(), chunked, 400, "REQUEST_INVALID")
	if reads.Load() != 0 {
		t.Fatal("denied or invalid request reached the list Query")
	}

	page := read(book, "", listToken, nil, 200, "")
	items, ok := page["items"].([]any)
	if !ok || len(items) != 2 || len(page) != 4 || page["total"] != float64(2) ||
		page["page"] != float64(0) || page["size"] != float64(20) {
		t.Fatal("unexpected default list page")
	}

	// The same authority fixture also protects the existing GET and confirms
	// a list token cannot be presented there or on the create route.
	options.Callers = append([]tradingrecord.OwnerQueryCaller(nil), options.Callers...)
	options.Callers[0].ListImportSessionsAllowed = false
	options.Callers[0].GetImportSessionAllowed = true
	options.Callers[0].CreateImportAllowed = true
	base := h.options(t)
	creation := importing.AdmissionOptions{
		NextID: base.NextID, Now: base.Now, ResolvePins: base.ResolvePins, ReplayProbeTimeout: base.ReplayProbeTimeout,
	}
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewOwnerRuntimeHTTP(h.runner, options, nil, nil, tradingrecord.OwnerListSelection{}, nil, nil, true, &creation, nil, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	single := httptest.NewTLSServer(handler)
	t.Cleanup(func() { single.Close(); close() })
	before := id.calls.Load()
	postImport(t, single, listToken, "list-token", importBody, 401, "USER_DELEGATION_INVALID")
	r := sessionRequest(t, single.URL, "1", http.MethodGet, listToken, nil)
	sessionResponseAt(t, single.Client(), r, 401, "USER_DELEGATION_INVALID")
	if id.calls.Load() != before {
		t.Fatal("list scope crossed into get or create")
	}
	r = sessionRequest(t, single.URL, "1", http.MethodGet, id.sign(importAudience, importGetScope), nil)
	view := sessionResponseAt(t, single.Client(), r, 200, "")
	if !reflect.DeepEqual(view, items[1]) {
		t.Fatal("list and single GET DTOs differ")
	}

	page = read(book, "?%73ize=%31&page=2147483647", listToken, nil, 200, "")
	if items, ok := page["items"].([]any); !ok || len(items) != 0 || page["total"] != float64(2) {
		t.Fatal("valid encoding or empty-page count was lost")
	}
	read(book, "", id.signFor(importAudience, importListScope, "9007199254740994"), nil, 404, "RESOURCE_NOT_FOUND")
	read("12345", "", listToken, nil, 404, "RESOURCE_NOT_FOUND")
	if _, err := h.other.Exec(h.ctx, `UPDATE trading_books SET status='ARCHIVED' WHERE id=$1`, bookID); err != nil {
		t.Fatal(err)
	}
	read(book, "", listToken, nil, 410, "RESOURCE_DELETED")
	if count(t, h, "trading_import_sessions") != 2 || count(t, h, "trading_idempotency") != 0 {
		t.Fatal("list created or mutated admission state")
	}
}

func TestImportSessionListHTTPRequiresExplicitCallerAndBudget(t *testing.T) {
	h := admissionSetup(t)
	id := newImportHTTPIdentity(t)
	op := id.options
	op.Callers[0].CreateImportAllowed = false
	token := id.sign(importAudience, importListScope)

	denied := importListServer(t, h.pool, h.runner, op, 4096)
	book := request().BookID
	sessionResponseAt(t, denied.Client(), importListRequest(t, denied.URL, book, "", token, nil), 403, "CALLER_NOT_ALLOWED")
	if id.calls.Load() != 0 {
		t.Fatal("default-denied caller reached authority")
	}

	op.Callers[0].ListImportSessionsAllowed = true
	module, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := module.NewImportSessionListHTTP(h.runner, op, 0); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("list handler accepted a missing response budget", err)
	}
	h.seedSessionList(t, 2)
	limited := importListServer(t, h.pool, h.runner, op, 64)
	sessionResponseAt(t, limited.Client(), importListRequest(t, limited.URL, book, "", token, nil), 503, "TRADING_REVIEW_UNAVAILABLE")

	op.Callers[0].ID = "other-service"
	if _, _, err := module.NewImportSessionListHTTP(h.runner, op, 4096); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("list permission was granted to a caller outside ADR-093", err)
	}
}

func TestImportSessionListHTTPDistinguishesAuthorityAndRequestDeadlines(t *testing.T) {
	h := admissionSetup(t)
	id := newImportHTTPIdentityAt(t, func() time.Time { return instant }, func(ctx context.Context, _ int32) {
		<-ctx.Done()
	})
	options := id.options
	options.Callers[0].CreateImportAllowed = false
	options.Callers[0].ListImportSessionsAllowed = true

	for _, tc := range []struct {
		request, authority time.Duration
		status             int
		code               string
	}{
		{2 * time.Second, 250 * time.Millisecond, 503, "AUTHORITY_UNAVAILABLE"},
		{500 * time.Millisecond, 500 * time.Millisecond, 504, "REQUEST_DEADLINE_EXCEEDED"},
	} {
		options.RequestTimeout, options.AuthorityTimeout = tc.request, tc.authority
		server := importListServer(t, h.pool, h.runner, options, 4096)
		token := id.sign(importAudience, importListScope)
		r := importListRequest(t, server.URL, request().BookID, "", token, nil)
		sessionResponseAt(t, server.Client(), r, tc.status, tc.code)
	}
}
