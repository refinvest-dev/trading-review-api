package bootstrap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

func TestImportPreparationRequiresLiveBoundedStartupParent(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"nil", nil, command.ErrUnavailable},
		{"unbounded", context.Background(), command.ErrUnavailable},
		{"canceled", canceled, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			create, err := PrepareImportCreator(tc.ctx, nil, nil, config.ImportPins{}, ImportCreationOptions{})
			if create != nil || !errors.Is(err, tc.want) {
				t.Fatal("invalid startup context accepted", err)
			}
		})
	}
}

func TestHealthOnlyRuntimeIgnoresPinInputsAndMountsNoImportRoute(t *testing.T) {
	for _, role := range []string{config.API, config.Worker} {
		t.Run(role, func(t *testing.T) {
			base := runtimeConfig(t, role)
			cfg, err := config.Load(role, func(key string) (string, bool) {
				switch key {
				case "TRADING_REVIEW_DATABASE_URL":
					return base.DatabaseURL, true
				case "TRADING_REVIEW_IMPORT_PIN_DIRECTORY":
					return "private-invalid-pin-directory", true
				case "TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT":
					return "private-invalid-timeout", true
				}
				return "", false
			})
			if err != nil {
				t.Fatal("unused pin inputs affected runtime config", err)
			}

			r, err := open(context.Background(), cfg, logging.New(io.Discard, slog.LevelInfo, role))
			if err != nil {
				t.Fatal("health-only runtime attempted pin preparation", err)
			}
			defer r.pool.Close()

			response := httptest.NewRecorder()
			r.handler().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/imports", nil))
			if response.Code != http.StatusNotFound {
				t.Fatal("pin settings implicitly mounted a business route")
			}
		})
	}
}
