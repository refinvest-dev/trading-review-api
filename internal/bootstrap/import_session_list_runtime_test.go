package bootstrap

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

func TestImportSessionListRuntimeSelectionAndBudget(t *testing.T) {
	original := ownerMaterial(t)
	for _, tc := range []struct {
		name       string
		change     func(map[string]any, map[string]any)
		wantBytes  int
		wantPermit bool
		invalid    bool
	}{
		{name: "legacy snapshot", change: func(map[string]any, map[string]any) {}},
		{name: "list only default deny", change: func(v, _ map[string]any) {
			v["metadataEnabled"], v["importSessionListEnabled"], v["importSessionListResponseBytes"] = false, true, 1024
		}, wantBytes: 1024},
		{name: "explicit grant", change: func(v, caller map[string]any) {
			v["importSessionListEnabled"], v["importSessionListResponseBytes"] = true, tradingrecord.MaxImportSessionListResponseBytes
			caller["listImportSessionsAllowed"] = true
		}, wantBytes: tradingrecord.MaxImportSessionListResponseBytes, wantPermit: true},
		{name: "missing budget", change: func(v, _ map[string]any) { v["importSessionListEnabled"] = true }, invalid: true},
		{name: "disabled with budget", change: func(v, _ map[string]any) { v["importSessionListResponseBytes"] = 1024 }, invalid: true},
		{name: "over budget", change: func(v, _ map[string]any) {
			v["importSessionListEnabled"], v["importSessionListResponseBytes"] = true, tradingrecord.MaxImportSessionListResponseBytes+1
		}, invalid: true},
		{name: "zero budget", change: func(v, _ map[string]any) {
			v["importSessionListEnabled"], v["importSessionListResponseBytes"] = true, 0
		}, invalid: true},
		{name: "non-integer budget", change: func(v, _ map[string]any) {
			v["importSessionListEnabled"], v["importSessionListResponseBytes"] = true, 1.5
		}, invalid: true},
		{name: "disabled with grant", change: func(_, caller map[string]any) { caller["listImportSessionsAllowed"] = true }, invalid: true},
		{name: "non-Core caller", change: func(v, caller map[string]any) {
			v["importSessionListEnabled"], v["importSessionListResponseBytes"] = true, 1024
			caller["listImportSessionsAllowed"], caller["id"] = true, "gateway"
		}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := maps.Clone(original)
			caller := maps.Clone(original["callers"].([]any)[0].(map[string]any))
			values["callers"] = []any{caller}
			tc.change(values, caller)
			raw, err := json.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}

			selection, err := decodeOwnerRuntime(raw, 10*time.Second)
			if tc.invalid {
				if !errors.Is(err, errOwnerRuntime) {
					t.Fatal("invalid list configuration accepted")
				}
				return
			}
			if err != nil || selection.importSessionListBytes != tc.wantBytes ||
				selection.admission.Callers[0].ListImportSessionsAllowed != tc.wantPermit {
				t.Fatal("list settings lost", err)
			}
		})
	}
}

func TestImportSessionListRuntimeMountsAlone(t *testing.T) {
	f := newListRuntimeFixture(t)
	cfg := f.config(t, listRuntimeMode{})
	f.material["metadataEnabled"] = false
	f.material["importSessionListEnabled"] = true
	f.material["importSessionListResponseBytes"] = 1024
	cfg.OwnerQueryFile = ownerFile(t, f.material)

	r, err := open(testStartup(t), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role))
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()
	for path, status := range map[string]int{
		"/internal/trading-review/v1/books/1/imports":   http.StatusUnauthorized,
		"/internal/trading-review/v1/import-sessions/1": http.StatusNotFound,
		"/internal/trading-review/v1/books/1":           http.StatusNotFound,
		"/internal/trading-review/v1/accounts":          http.StatusNotFound,
	} {
		response := httptest.NewRecorder()
		r.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "https://localhost"+path, nil))
		if response.Code != status {
			t.Fatalf("%s: code %d, want %d", path, response.Code, status)
		}
	}
	if f.calls.Load() != 0 {
		t.Fatal("list-only runtime consulted authority before ingress authentication")
	}
}

func TestImportSessionListRuntimePreservesLegacyBookRouting(t *testing.T) {
	f := newListRuntimeFixture(t)
	cfg := f.config(t, listRuntimeMode{metadata: true})
	r, err := open(testStartup(t), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role))
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeResources()

	// Metadata handles the legacy Book path prefix. After checking current
	// authority it rejects the additional segment as an invalid Book ID.
	response := httptest.NewRecorder()
	r.handler.ServeHTTP(response, listRuntimeRequest(
		"/internal/trading-review/v1/books/1/imports", f.sign("trading-review:owner:read"),
	))
	if response.Code != http.StatusBadRequest || f.calls.Load() != 1 {
		t.Fatalf("legacy metadata routing changed: status=%d authority calls=%d", response.Code, f.calls.Load())
	}
}
