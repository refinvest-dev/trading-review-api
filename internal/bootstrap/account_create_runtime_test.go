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

const accountCreateRuntimeScope = "trading-review:owner:accounts:create"
const accountCreateRuntimePath = "/internal/trading-review/v1/accounts"

func TestAccountCreateRuntimeRequiresAnExplicitAllocatorAndKeepsLegacyDefaults(t *testing.T) {
	base := ownerMaterial(t)
	original, _ := json.Marshal(base)
	read, err := decodeOwnerRuntime(original, 10*time.Second)
	if err != nil || !read.metadataEnabled || read.accountCreateEnabled || read.admission.Callers[0].CreateAccountAllowed {
		t.Fatal("legacy snapshot inherited an Account write", err)
	}
	base["metadataEnabled"], base["accountCreateEnabled"] = false, true
	base["snowflakeNode"], base["snowflakeTimeout"] = 0, "1s"
	valid, _ := json.Marshal(base)
	write, err := decodeOwnerRuntime(valid, 10*time.Second)
	if err != nil || write.metadataEnabled || !write.accountCreateEnabled || write.snowflakeNode != 0 ||
		write.snowflakeTimeout != time.Second || write.admission.Callers[0].CreateAccountAllowed {
		t.Fatal("explicit node zero or denied caller was not retained", err)
	}
	for _, test := range []struct {
		name, field string
		value       any
	}{
		{"null selector", "accountCreateEnabled", nil},
		{"string selector", "accountCreateEnabled", "true"},
		{"missing node", "snowflakeNode", "0"},
		{"node range", "snowflakeNode", 1024},
		{"node precision", "snowflakeNode", 1.5},
		{"null timeout", "snowflakeTimeout", nil},
		{"invalid timeout", "snowflakeTimeout", "0s"},
		{"over budget", "snowflakeTimeout", "30s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields := make(map[string]any)
			if err := json.Unmarshal(valid, &fields); err != nil {
				t.Fatal(err)
			}
			fields[test.field] = test.value
			raw, _ := json.Marshal(fields)
			if _, err := decodeOwnerRuntime(raw, 10*time.Second); !errors.Is(err, errOwnerRuntime) {
				t.Fatal("invalid write setup accepted", err)
			}
		})
	}
}

func writeRuntimeRequest(token string) *http.Request {
	r := httptest.NewRequest("POST", "https://go.invalid"+accountCreateRuntimePath,
		strings.NewReader(`{"venue":"BINANCE","displayName":"runtime fixture"}`))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
	r.Header.Set("X-RefInvest-User-Delegation", token)
	r.Header.Set("Idempotency-Key", "runtime-key")
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestMainCompositionSelectsAccountCreateWithoutEnablingReads(t *testing.T) {
	f := newListRuntimeFixture(t)
	for _, test := range []struct {
		name      string
		mode      listRuntimeMode
		status    int
		code      string
		authority int32
	}{
		{"default write-off", listRuntimeMode{metadata: true}, 404, "RESOURCE_NOT_FOUND", 0},
		{"write without permission", listRuntimeMode{accountCreate: true}, 403, "CALLER_NOT_ALLOWED", 0},
		{"write with permission", listRuntimeMode{accountCreate: true, createPermission: true}, 503, "AUTHORITY_UNAVAILABLE", 1},
		{"permission without selection", listRuntimeMode{metadata: true, createPermission: true}, 0, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, err := open(testStartup(t), f.config(t, test.mode), logging.New(io.Discard, slog.LevelInfo, config.API))
			if test.status == 0 {
				if r != nil || !errors.Is(err, errOwnerRuntime) {
					t.Fatal("unselected write permission accepted", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer r.closeResources()
			w := httptest.NewRecorder()
			before := f.calls.Load()
			r.handler.ServeHTTP(w, writeRuntimeRequest(f.sign(accountCreateRuntimeScope)))
			var body struct{ Code string }
			if w.Code != test.status || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code != test.code ||
				f.calls.Load()-before != test.authority {
				t.Fatal("unexpected write route", w.Code, w.Body.String())
			}
			if test.mode.accountCreate {
				w = httptest.NewRecorder()
				r.handler.ServeHTTP(w, listRuntimeRequest(accountCreateRuntimePath, f.sign("trading-review:owner:accounts:list")))
				if w.Code != 404 {
					t.Fatal("write-only topology mounted a read", w.Code)
				}
			}
		})
	}
}

func TestMainAccountCreateSharesTheExistingOwnerAdmissionWindow(t *testing.T) {
	f := newListRuntimeFixture(t)
	f.block.Store(true)
	r, err := open(testStartup(t),
		f.config(t, listRuntimeMode{accountList: true, accountPermission: true, accountCreate: true, createPermission: true, maxInFlight: 1}),
		logging.New(io.Discard, slog.LevelInfo, config.API))
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()
	create := httptest.NewRecorder()
	done := make(chan struct{})
	token := f.sign(accountCreateRuntimeScope)
	go func() {
		defer close(done)
		r.handler.ServeHTTP(create, writeRuntimeRequest(token))
	}()
	defer func() { close(f.release); <-done }()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("write did not occupy the shared authority slot")
	}
	received := f.calls.Load()
	list := httptest.NewRecorder()
	r.handler.ServeHTTP(list, listRuntimeRequest(accountCreateRuntimePath, f.sign("trading-review:owner:accounts:list")))
	if list.Code != 503 || f.calls.Load() != received {
		t.Fatal("read bypassed occupied write slot", list.Code)
	}
}
