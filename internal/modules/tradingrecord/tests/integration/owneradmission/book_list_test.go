package owneradmission_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	fixture "github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

const bookScope = "trading-review:owner:books:list"
const bookListPath = "/internal/trading-review/v1/accounts/" + accountID + "/books"

// The existing Go signer/TLS authority peer are protocol fixtures, not Core issuer/Member/Main.
func bookListIdentity(t *testing.T, a *authorityFixture) (tradingrecord.OwnerQueryAdmissionOptions, func(string) string) {
	t.Helper()
	o, sign := accountListIdentity(t, a)
	o.Callers[0].ListAccountsAllowed = false
	o.Callers[0].ListBooksAllowed = true
	return o, sign
}

func bookHTTPRequest(t *testing.T, server *httptest.Server, compact, path string) (int, map[string]json.RawMessage) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+serviceCredential)
	request.Header.Set("X-RefInvest-User-Delegation", compact)
	request.Header.Set("Traceparent", incomingTrace)
	request.Header.Set("Tracestate", "vendor=value")
	request.Header.Set("Baggage", "must-not-propagate=value")
	request.Header.Set("X-Owner-ID", "9007199254740994")

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal("Book TLS request failed", err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("WWW-Authenticate") != "" || response.Header.Get("Location") != "" {
		t.Fatal("unsafe Book response headers")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	var fields map[string]json.RawMessage
	if err != nil || len(body) > 2<<20 || json.Unmarshal(body, &fields) != nil {
		t.Fatal("invalid bounded Book response")
	}
	return response.StatusCode, fields
}

func TestBookListTLSPostgresPreservesArchiveVisibilityAndParentErrors(t *testing.T) {
	a := newAuthority(t)
	o, sign := bookListIdentity(t, a)
	db := fixture.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Other.Exec(ctx, sql); err != nil {
			t.Fatal("fixture SQL failed", err)
		}
	}
	exec(`UPDATE trading_books SET created_at='2026-11-29',updated_at='2026-11-29';
INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at)
VALUES(811,9007199254740993,'BINANCE','empty','ARCHIVED',0,'2026-11-29','2026-11-29');
INSERT INTO trading_books(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,deletion_generation,created_at,updated_at) VALUES
(801,9223372036854775806,9007199254740993,'BINANCE','archived','LINEAR_PERPETUAL','ONE_WAY','USDT','Asia/Seoul','ARCHIVED',0,'2026-11-28','2026-11-28'),
(802,9223372036854775806,9007199254740993,'BINANCE','pending','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','DELETION_PENDING',1,'2026-11-28','2026-11-28'),
(803,9223372036854775806,9007199254740993,'BINANCE','tombstone','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',0,'2026-11-28','2026-11-28');
INSERT INTO trading_deleted_resources VALUES(9007199254740993,'TRADING_BOOK',803,1),
(9007199254740994,'TRADING_ACCOUNT',9223372036854775806,2),
(9007199254740993,'TRADING_BOOK',9223372036854775806,3)`)
	handler, close, err := module.NewBookListHTTP(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	compact := sign(bookScope)

	for _, parentStatus := range []string{"ACTIVE", "ARCHIVED"} {
		for _, status := range []string{"ACTIVE", "ARCHIVED"} {
			t.Run(parentStatus+"/"+status, func(t *testing.T) {
				if _, err := db.Other.Exec(ctx, `UPDATE trading_accounts SET status=$1 WHERE id=9223372036854775806`, parentStatus); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Other.Exec(ctx, `UPDATE trading_books SET status=$1 WHERE id=9223372036854775807`, status); err != nil {
					t.Fatal(err)
				}
				before := a.calls.Load()
				statusCode, fields := bookHTTPRequest(t, server, compact, bookListPath)
				var items []map[string]json.RawMessage
				if statusCode != 200 || string(fields["total"]) != "2" || json.Unmarshal(fields["items"], &items) != nil || len(items) != 2 || a.calls.Load()-before != 1 {
					t.Fatal("archive/owner/tombstone snapshot failed", statusCode)
				}
				if len(items[0]) != 9 || string(items[0]["id"]) != `"9223372036854775807"` || string(items[0]["tradingAccountId"]) != `"`+accountID+`"` || string(items[0]["status"]) != `"`+status+`"` || items[0]["displayName"] != nil {
					t.Fatal("incorrect Book projection")
				}
			})
		}
	}
	trace := a.trace.Load()
	if trace == nil || trace.parent == incomingTrace || trace.state != "vendor=value" || trace.baggage != "" {
		t.Fatal("unsafe authority trace")
	}
	for _, test := range []struct {
		token, path, code string
		status            int
		checks            int32
	}{
		{compact, bookListPath + "?page=2147483647&size=100", "", 200, 1},
		{compact, "/internal/trading-review/v1/accounts/811/books", "", 200, 1},
		{compact, "/internal/trading-review/v1/accounts/202/books", "RESOURCE_NOT_FOUND", 404, 1},
		{compact, "/internal/trading-review/v1/accounts/999/books", "RESOURCE_NOT_FOUND", 404, 1},
		{compact, bookListPath + "?page=0&%70age=0", "INVALID_REQUEST", 400, 1},
		{compact, "/internal/trading-review/v1/accounts/%39%32%32%33%33%37%32%30%33%36%38%35%34%37%37%35%38%30%36/books?size=1", "", 200, 1},
		{sign("trading-review:owner:read"), bookListPath, "USER_DELEGATION_INVALID", 401, 0},
		{sign("trading-review:owner:accounts:list"), bookListPath, "USER_DELEGATION_INVALID", 401, 0},
	} {
		before := a.calls.Load()
		code, fields := bookHTTPRequest(t, server, test.token, test.path)
		if code != test.status || a.calls.Load()-before != test.checks {
			t.Fatal("Book profile/input/parent error priority failed", code)
		}
		if test.code != "" && string(fields["code"]) != `"`+test.code+`"` {
			t.Fatal("wrong Book error")
		}
		if code == 200 && (test.path == bookListPath+"?page=2147483647&size=100" || test.path == "/internal/trading-review/v1/accounts/811/books") && string(fields["items"]) != "[]" {
			t.Fatal("empty list became null/nonempty")
		}
	}
	a.deny.Store(true)
	if status, fields := bookHTTPRequest(t, server, compact, bookListPath); status != 403 || string(fields["code"]) != `"MEMBER_ACCESS_DENIED"` {
		t.Fatal("current Member deny ignored")
	}
	a.deny.Store(false)

	// Fixture SQL commits during the authority RPC, before the resource read starts.
	// This is not the actual deletion Use Case/whole writer graph.
	hook := func() {
		if _, err := db.Other.Exec(ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806;
INSERT INTO trading_deleted_resources VALUES(9007199254740993,'TRADING_ACCOUNT',9223372036854775806,4)`); err != nil {
			t.Error("fixture Guard commit failed")
		}
	}
	a.beforeReply.Store(&hook)
	status, fields := bookHTTPRequest(t, server, compact, bookListPath)
	a.beforeReply.Store(nil)
	if status != 410 || string(fields["code"]) != `"RESOURCE_DELETED"` {
		t.Fatal("authority-time deletion became an empty success")
	}
	exec(`DELETE FROM trading_books WHERE account_id=9223372036854775806;
DELETE FROM trading_accounts WHERE id=9223372036854775806`)
	if status, fields := bookHTTPRequest(t, server, compact, bookListPath); status != 410 || string(fields["code"]) != `"RESOURCE_DELETED"` {
		t.Fatal("owned proof lost after fixture purge")
	}

	server.Close()
	close()
	if err := db.Pool.Ping(ctx); err != nil {
		t.Fatal("Book capability closed borrowed pool")
	}
	closed := httptest.NewTLSServer(handler)
	defer closed.Close()
	if status, _ := bookHTTPRequest(t, closed, compact, bookListPath); status != 503 {
		t.Fatal("closed Book capability admitted request")
	}
}

func TestBookListTLSActual100AndLargeOffsetUseExistingReadOnlyQuery(t *testing.T) {
	a := newAuthority(t)
	o, sign := bookListIdentity(t, a)
	db := fixture.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_, err := db.Other.Exec(ctx, `UPDATE trading_books SET created_at='2026-11-29',updated_at='2026-11-29';
INSERT INTO trading_books(id,account_id,owner_member_id,venue,display_name,product_family,position_mode,settlement_asset,review_timezone,status,deletion_generation,created_at,updated_at)
SELECT id,9223372036854775806,9007199254740993,'BINANCE','fixture','LINEAR_PERPETUAL','ONE_WAY','USDT','Asia/Seoul','ARCHIVED',0,'2026-11-29','2026-11-29' FROM generate_series(10000,10098) id`)
	if err != nil {
		t.Fatal("100-row fixture failed", err)
	}
	fingerprint := func() string {
		t.Helper()
		var value string
		err := db.Other.QueryRow(ctx, `SELECT md5(jsonb_build_object('accounts',(SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id) FROM trading_accounts a),'books',(SELECT jsonb_agg(to_jsonb(b) ORDER BY b.id) FROM trading_books b),'tombstones',(SELECT jsonb_agg(to_jsonb(d) ORDER BY d.target_id,d.target_type,d.owner_member_id) FROM trading_deleted_resources d))::text)`).Scan(&value)
		if err != nil {
			t.Fatal("fixture fingerprint failed", err)
		}
		return value
	}
	before := fingerprint()
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	handler, close, err := module.NewBookListHTTP(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	compact := sign(bookScope)
	status, fields := bookHTTPRequest(t, server, compact, bookListPath+"?size=100")
	var items []map[string]json.RawMessage
	if status != 200 || string(fields["total"]) != "100" || json.Unmarshal(fields["items"], &items) != nil || len(items) != 100 || len(fields["items"]) <= 16<<10 {
		t.Fatal("actual100 page/large body failed", status)
	}
	if string(items[0]["id"]) != `"9223372036854775807"` || string(items[1]["id"]) != `"10098"` || string(items[99]["id"]) != `"10000"` {
		t.Fatal("stable bigint order lost")
	}
	status, fields = bookHTTPRequest(t, server, compact, bookListPath+"?page=2147483647&size=100")
	if status != 200 || string(fields["total"]) != "100" || string(fields["items"]) != "[]" {
		t.Fatal("int64 offset/empty count failed")
	}
	if fingerprint() != before {
		t.Fatal("metadata request changed Account/Book/Guard state")
	}
}

func TestBookListModuleAdmissionDefaultDenyCancellationAndDBFailure(t *testing.T) {
	a := newAuthority(t)
	o, sign := bookListIdentity(t, a)
	db := fixture.Open(t)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	o.Callers[0].ListBooksAllowed = false
	o.Callers[0].ReadAllowed = true
	list, close, err := module.NewBookListAdmission(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	request := owneradmission.Request{ServiceCredential: serviceCredential, Delegation: sign(bookScope), ResourceID: "9007199254740994"}
	input := owneradmission.BookListQuery{AccountID: accountID, Size: 20}
	if _, err := list.ListBooks(context.Background(), request, input); !errors.Is(err, owneradmission.ErrForbidden) || a.calls.Load() != 0 {
		t.Fatal("metadata permission granted Book list")
	}

	o.Callers[0].ListBooksAllowed = true
	list, closeAllowed, err := module.NewBookListAdmission(runner, o)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAllowed()
	ctx, cancel := context.WithCancel(context.Background())
	hook := func() { cancel() }
	a.beforeReply.Store(&hook)
	value, err := list.ListBooks(ctx, request, input)
	a.beforeReply.Store(nil)
	if !errors.Is(err, context.Canceled) || value.Total != 0 {
		t.Fatal("authority cancellation returned a Book page")
	}
	if _, err := db.Other.Exec(context.Background(), `ALTER TABLE trading_books RENAME TO unavailable_books`); err != nil {
		t.Fatal("failure fixture failed", err)
	}
	value, err = list.ListBooks(context.Background(), request, input)
	if !errors.Is(err, ownerquery.ErrUnavailable) || value.Total != 0 {
		t.Fatal("DB failure became empty success")
	}
	if _, _, err := module.NewBookListHTTP(nil, o); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("missing Runner accepted")
	}
	var missing *tradingrecord.Module
	if _, _, err := missing.NewBookListAdmission(runner, o); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("nil module admitted Book list")
	}
}
