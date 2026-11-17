package config

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func values(input map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := input[key]
		return v, ok
	}
}

func TestInvalidSettingsDoNotExposeTheirValues(t *testing.T) {
	for _, entry := range []struct{ key, value string }{
		{"TRADING_REVIEW_API_ADDR", "private-secret-with-invalid-address"},
		{"TRADING_REVIEW_API_ADDR", "127.0.0.1:private-port"},
		{"TRADING_REVIEW_API_ADDR", "127.0.0.1:65536"},
		{"TRADING_REVIEW_API_ADDR", "127.0.0.1:"},
		{"TRADING_REVIEW_LOG_LEVEL", "private-secret-level"},
		{"TRADING_REVIEW_TX_CLEANUP_TIMEOUT", "private-secret-duration"},
		{"TRADING_REVIEW_DB_MAX_CONNS", "private-secret-count"},
	} {
		_, err := Load(API, values(map[string]string{"TRADING_REVIEW_DATABASE_URL": "secret-database-url", entry.key: entry.value}))
		if err == nil ||
			strings.Contains(err.Error(), entry.value) ||
			strings.Contains(err.Error(), "secret-database-url") {
			t.Fatalf("unsafe validation result: %v", err)
		}
	}
}

func TestRoleSpecificSettingsAndRedactedLogging(t *testing.T) {
	input := map[string]string{
		"TRADING_REVIEW_DATABASE_URL": "postgres://user:private-secret@localhost/db",
		"TRADING_REVIEW_API_ADDR":     "127.0.0.1:0",
	}
	api, err := Load(API, values(input))
	if err != nil {
		t.Fatal(err)
	}

	worker, err := Load(Worker, values(input))
	if err != nil {
		t.Fatal(err)
	}

	if api.Address == worker.Address || worker.Role != Worker {
		t.Fatal("worker inherited API listener")
	}

	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("configured", "config", api)
	if strings.Contains(output.String(), "private-secret") ||
		strings.Contains(output.String(), "postgres://") {
		t.Fatal("configuration logging exposed database URL")
	}
}
