package bootstrap

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/ledgerread"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

const (
	ledgerGetPath  = "/internal/trading-review/v1/ledger-revisions/3f2a9c10-5b7e-4d21-9a44-0c1d2e3f4a5b"
	ledgerListPath = "/internal/trading-review/v1/books/1/ledger-revisions"
)

func TestLedgerRevisionReadsAreMountedOnlyWhenSelected(t *testing.T) {
	for _, tc := range []struct {
		name      string
		settings  map[string]any
		get, list int
	}{
		{"off by default", map[string]any{"accountListEnabled": true}, http.StatusNotFound, http.StatusNotFound},
		{"single only", map[string]any{"ledgerRevisionGetEnabled": true}, http.StatusUnauthorized, http.StatusNotFound},
		{"list only", map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": 1024},
			http.StatusNotFound, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newListRuntimeFixture(t)
			cfg := f.config(t, listRuntimeMode{})
			f.material["metadataEnabled"] = false
			for name, value := range tc.settings {
				f.material[name] = value
			}
			cfg.OwnerQueryFile = ownerFile(t, f.material)

			r, err := open(testStartup(t), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role))
			if err != nil {
				t.Fatal(err)
			}
			defer r.closeResources()
			for path, status := range map[string]int{ledgerGetPath: tc.get, ledgerListPath: tc.list} {
				response := httptest.NewRecorder()
				r.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "https://localhost"+path, nil))
				if response.Code != status {
					t.Fatalf("%s: code %d, want %d", path, response.Code, status)
				}
			}
			if f.calls.Load() != 0 {
				t.Fatal("authority was asked before ingress authentication")
			}
		})
	}
}

func TestLedgerRevisionListTakesItsBudgetExactlyWhileItIsOn(t *testing.T) {
	for name, tc := range map[string]struct {
		settings map[string]any
		accepted bool
	}{
		"smallest":          {map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": 1}, true},
		"largest":           {map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": ledgerread.MaxListResponseBytes}, true},
		"over the largest":  {map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": ledgerread.MaxListResponseBytes + 1}, false},
		"zero":              {map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": 0}, false},
		"not an integer":    {map[string]any{"ledgerRevisionListEnabled": true, "ledgerRevisionListResponseBytes": 1.5}, false},
		"missing":           {map[string]any{"ledgerRevisionListEnabled": true}, false},
		"while it is off":   {map[string]any{"ledgerRevisionListResponseBytes": 1024}, false},
		"of the other list": {map[string]any{"ledgerRevisionListEnabled": true, "importSessionListResponseBytes": 1024}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newOwnerSettings(t)
			for field, value := range tc.settings {
				s.file[field] = value
			}
			if tc.accepted {
				s.mustAccept(t)
			} else {
				s.mustRefuse(t)
			}
		})
	}
}
