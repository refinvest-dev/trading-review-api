package owneradmission_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	fixture "github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

const incomingTrace = "00-12345678901234567890123456789012-1234567890123456-01"

func httpRequest(t *testing.T, server *httptest.Server, token, path string) (int, map[string]json.RawMessage) {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+serviceCredential)
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Traceparent", incomingTrace)
	r.Header.Set("Tracestate", "vendor=value")
	r.Header.Set("Baggage", "token=must-not-propagate")
	r.Header.Set("X-Owner-ID", "9007199254740994")
	response, err := server.Client().Do(r)
	if err != nil {
		t.Fatal("TLS metadata request failed", err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("WWW-Authenticate") != "" || response.Header.Get("Location") != "" {
		t.Fatal("unsafe HTTP response headers")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (16<<10)+1))
	var fields map[string]json.RawMessage
	if err != nil || len(data) > 16<<10 || json.Unmarshal(data, &fields) != nil {
		t.Fatal("invalid bounded response")
	}
	return response.StatusCode, fields
}

func TestTLSHTTPKotlinTokenAuthorityAndPostgresGuard(t *testing.T) {
	v := load(t)
	c := v.Cases[0]
	a := newAuthority(t)
	db := fixture.Open(t)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	h, close, err := bootstrap.NewOwnerQueryHTTP(db.Pool, runner, options(t, v, a, c.Now))
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	server := httptest.NewTLSServer(h)
	defer server.Close()
	accountPath := "/internal/trading-review/v1/accounts/" + accountID
	bookPath := "/internal/trading-review/v1/books/" + bookID
	for _, path := range []string{accountPath, bookPath} {
		status, fields := httpRequest(t, server, c.Token, path)
		if status != 200 || len(fields) == 0 || fields["ownerId"] != nil || fields["deletionGeneration"] != nil {
			t.Fatal("authenticated metadata/owner binding failed")
		}
	}
	observed := a.trace.Load()
	if observed == nil || !strings.HasPrefix(observed.parent, "00-12345678901234567890123456789012-") || observed.parent == incomingTrace || observed.state != "vendor=value" || observed.baggage != "" {
		t.Fatal("validated trace did not cross authority transport safely")
	}
	for _, tc := range []struct {
		token, path, code string
		status            int
		calls             int32
	}{
		{"invalid.token.signature", accountPath + "?ownerId=2", "USER_DELEGATION_INVALID", 401, 0},
		{c.Token, accountPath + "?ownerId=2", "INVALID_REQUEST", 400, 1},
		{c.Token, "/internal/trading-review/v1/books/302", "RESOURCE_NOT_FOUND", 404, 1},
		{c.Token, "/internal/trading-review/v1/accounts/%31", "INVALID_REQUEST", 400, 1},
	} {
		before := a.calls.Load()
		status, fields := httpRequest(t, server, tc.token, tc.path)
		if status != tc.status || string(fields["code"]) != `"`+tc.code+`"` || a.calls.Load()-before != tc.calls || string(fields["traceId"]) != `"12345678901234567890123456789012"` {
			t.Fatal("authentication/input/ownership error priority failed")
		}
	}
	a.deny.Store(true)
	if status, fields := httpRequest(t, server, c.Token, bookPath); status != 403 || string(fields["code"]) != `"MEMBER_ACCESS_DENIED"` {
		t.Fatal("fresh Member denial ignored")
	}
	a.deny.Store(false)
	if _, err := db.Other.Exec(context.Background(), `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
		t.Fatal(err)
	}
	if status, fields := httpRequest(t, server, c.Token, bookPath); status != 410 || string(fields["code"]) != `"RESOURCE_DELETED"` {
		t.Fatal("HTTP ignored current parent deletion Guard")
	}
	if _, err := db.Other.Exec(context.Background(), `INSERT INTO trading_deleted_resources VALUES(9007199254740993,'TRADING_BOOK',9223372036854775807,1);
DELETE FROM trading_books WHERE id=9223372036854775807`); err != nil {
		t.Fatal(err)
	}
	if status, fields := httpRequest(t, server, c.Token, bookPath); status != 410 || string(fields["code"]) != `"RESOURCE_DELETED"` {
		t.Fatal("owned tombstone lost after purge")
	}
	close()
	if status, fields := httpRequest(t, server, c.Token, bookPath); status != 503 || string(fields["code"]) != `"OWNER_QUERY_UNAVAILABLE"` {
		t.Fatal("closed Handler accepted new admission")
	}
}

func TestBrowserAbortCancelsCoreRPCAndJoinsBeforeQuery(t *testing.T) {
	v := load(t)
	c := v.Cases[0]
	a := newAuthority(t)
	entered, release := make(chan struct{}), make(chan struct{})
	hook := func() { close(entered); <-release }
	a.beforeReply.Store(&hook)
	var queries atomic.Int32
	account := func(context.Context, ownerquery.Request) (ownerquery.Account, error) {
		queries.Add(1)
		return ownerquery.Account{ID: accountID}, nil
	}
	book := func(context.Context, ownerquery.Request) (ownerquery.Book, error) {
		queries.Add(1)
		return ownerquery.Book{ID: bookID}, nil
	}
	h, closeAdmission, err := tradingrecord.NewOwnerQueryHTTP(options(t, v, a, c.Now), account, book)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAdmission()
	joined := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r); close(joined) }))
	defer server.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/internal/trading-review/v1/accounts/"+accountID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+serviceCredential)
	r.Header.Set("X-RefInvest-User-Delegation", c.Token)
	done := make(chan error, 1)
	go func() {
		response, err := server.Client().Do(r)
		if response != nil {
			// The Handler may end before the closing client's socket does. It must have written nothing then.
			body, _ := io.ReadAll(response.Body)
			response.Body.Close()
			if len(body) != 0 {
				err = errors.New("the aborted request was answered")
			}
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Core callback not reached")
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal("browser abort did not cancel HTTP", err)
	}
	select {
	case <-joined:
	case <-time.After(3 * time.Second):
		t.Fatal("Go handler did not join after abort")
	}
	if queries.Load() != 0 {
		t.Fatal("canceled authority RPC started a query")
	}
}
