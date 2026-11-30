package bootstrap

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

const bookCreateRuntimeScope = "trading-review:owner:books:create"
const bookCreateRuntimePath = "/internal/trading-review/v1/accounts/9007199254740993/books"

func TestBookCreateRuntimeSelectionAndCallerGrantAreStrict(t *testing.T) {
	fields := ownerMaterial(t)
	decode := func() (ownerRuntime, error) {
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return decodeOwnerRuntime(raw, 10*time.Second)
	}

	reads, err := decode()
	if err != nil || !reads.metadataEnabled || reads.bookCreateEnabled || reads.admission.Callers[0].CreateBookAllowed {
		t.Fatal("legacy snapshot enabled Book creation", err)
	}

	fields["metadataEnabled"], fields["bookCreateEnabled"] = false, true
	fields["snowflakeNode"], fields["snowflakeTimeout"] = 0, "1s"
	selected, err := decode()
	if err != nil || selected.metadataEnabled || selected.accountCreateEnabled || !selected.bookCreateEnabled || selected.snowflakeNode != 0 {
		t.Fatal("Book-only selection did not retain explicit node zero", err)
	}

	for _, bad := range []any{nil, "true"} {
		fields["bookCreateEnabled"] = bad
		if _, err := decode(); !errors.Is(err, errOwnerRuntime) {
			t.Fatal("invalid Book selector accepted", err)
		}
	}
	fields["bookCreateEnabled"] = true
	delete(fields, "snowflakeNode")
	if _, err := decode(); !errors.Is(err, errOwnerRuntime) {
		t.Fatal("expected explicit node for Book-only selection", err)
	}

	fields["snowflakeNode"] = 0
	fields["callers"] = []any{map[string]any{
		"id": "core-api", "credentials": []string{strings.Repeat("A", 43)}, "readAllowed": false, "createBookAllowed": "true",
	}}
	if _, err := decode(); !errors.Is(err, errOwnerRuntime) {
		t.Fatal("invalid Book caller grant accepted", err)
	}
}

func bookRuntimeRequest(token string) *http.Request {
	r := httptest.NewRequest("POST", "https://go.invalid"+bookCreateRuntimePath,
		strings.NewReader(`{"displayName":"runtime book","productFamily":"LINEAR_PERPETUAL","positionMode":"ONE_WAY","settlementAsset":"USDT","reviewTimezone":"Asia/Seoul"}`))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Idempotency-Key", "runtime-book-key")
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestMainSelectsBookCreateWithAnIndependentProfile(t *testing.T) {
	f := newListRuntimeFixture(t)
	for _, test := range []struct {
		name, scope    string
		mode           listRuntimeMode
		status         int
		code           string
		authorityCalls int32
	}{
		{"default off", bookCreateRuntimeScope, listRuntimeMode{metadata: true}, 404, "RESOURCE_NOT_FOUND", 0},
		{"caller denied", bookCreateRuntimeScope, listRuntimeMode{bookCreate: true}, 403, "CALLER_NOT_ALLOWED", 0},
		{"Book grant and Account scope", accountCreateRuntimeScope, listRuntimeMode{bookCreate: true, bookCreatePermission: true}, 401, "USER_DELEGATION_INVALID", 0},
		{"Book grant and matching scope", bookCreateRuntimeScope, listRuntimeMode{bookCreate: true, bookCreatePermission: true}, 503, "AUTHORITY_UNAVAILABLE", 1},
		{"grant without selection", bookCreateRuntimeScope, listRuntimeMode{metadata: true, bookCreatePermission: true}, 0, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := open(testStartup(t), f.config(t, test.mode), logging.New(io.Discard, slog.LevelInfo, config.API))
			if test.status == 0 {
				if r != nil || !errors.Is(err, errOwnerRuntime) {
					t.Fatal("unselected Book grant was accepted", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer r.closeResources()

			before := f.calls.Load()
			response := httptest.NewRecorder()
			r.handler.ServeHTTP(response, bookRuntimeRequest(f.sign(test.scope)))
			var body struct{ Code string }
			if response.Code != test.status || json.Unmarshal(response.Body.Bytes(), &body) != nil || body.Code != test.code ||
				f.calls.Load()-before != test.authorityCalls {
				t.Fatal("unexpected Book POST", response.Code, response.Body.String(), f.calls.Load()-before)
			}
			if !test.mode.bookCreate {
				return
			}

			for _, request := range []*http.Request{
				listRuntimeRequest(bookCreateRuntimePath, f.sign("trading-review:owner:books:list")),
				writeRuntimeRequest(f.sign(accountCreateRuntimeScope)),
			} {
				response := httptest.NewRecorder()
				r.handler.ServeHTTP(response, request)
				if response.Code != 404 {
					t.Fatal("Book-only topology mounted another operation", response.Code)
				}
			}
		})
	}
}

func TestMainBookCreateSharesCapacityWithAccountCreateAndBookList(t *testing.T) {
	f := newListRuntimeFixture(t)
	f.block.Store(true)
	mode := listRuntimeMode{bookCreate: true, bookCreatePermission: true, accountCreate: true, createPermission: true,
		bookList: true, bookPermission: true, maxInFlight: 1}
	r, err := open(testStartup(t), f.config(t, mode), logging.New(io.Discard, slog.LevelInfo, config.API))
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()

	done := make(chan struct{})
	request := bookRuntimeRequest(f.sign(bookCreateRuntimeScope))
	go func() {
		defer close(done)
		r.handler.ServeHTTP(httptest.NewRecorder(), request)
	}()
	defer func() { close(f.release); <-done }()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Book POST did not occupy the shared authority slot")
	}

	before := f.calls.Load()
	for _, request := range []*http.Request{
		writeRuntimeRequest(f.sign(accountCreateRuntimeScope)),
		listRuntimeRequest(bookCreateRuntimePath, f.sign("trading-review:owner:books:list")),
	} {
		response := httptest.NewRecorder()
		r.handler.ServeHTTP(response, request)
		if response.Code != 503 || f.calls.Load() != before {
			t.Fatal("another operation bypassed Book's authority slot", response.Code, response.Body.String())
		}
	}
}
