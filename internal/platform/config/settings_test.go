package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSettingsFreezeAllConsumedInputsAcrossTypedConsumers(t *testing.T) {
	input := pinValues(t)
	for key, value := range map[string]string{
		"TRADING_REVIEW_DATABASE_URL":        "private-database-placeholder",
		"TRADING_REVIEW_API_ADDR":            "127.0.0.1:8101",
		"TRADING_REVIEW_WORKER_ADDR":         "127.0.0.1:8102",
		"TRADING_REVIEW_LOG_LEVEL":           "DEBUG",
		"TRADING_REVIEW_DB_MAX_CONNS":        "17",
		"TRADING_REVIEW_STARTUP_TIMEOUT":     "11s",
		"TRADING_REVIEW_PROBE_TIMEOUT":       "12s",
		"TRADING_REVIEW_TX_CLEANUP_TIMEOUT":  "13s",
		"TRADING_REVIEW_READ_HEADER_TIMEOUT": "14s",
		"TRADING_REVIEW_WRITE_TIMEOUT":       "15s",
		"TRADING_REVIEW_IDLE_TIMEOUT":        "16s",
		"TRADING_REVIEW_DRAIN_TIMEOUT":       "17s",
		"TRADING_REVIEW_FORCE_JOIN_TIMEOUT":  "18s",
	} {
		input[key] = value
	}
	wantPins, err := LoadImportPins(values(input))
	if err != nil {
		t.Fatal(err)
	}
	wantRuntime := make(map[string]Config)
	for _, role := range []string{API, Worker} {
		cfg, err := Load(role, values(input))
		if err != nil {
			t.Fatal(err)
		}
		wantRuntime[role] = cfg
	}

	calls := make(map[string]int)
	path := envFile(t, "TRADING_REVIEW_DATABASE_URL=file-fallback\n")
	settings, err := ReadSettings(path, func(key string) (string, bool) {
		calls[key]++
		return values(input)(key)
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range input {
		if calls[key] != 1 {
			t.Fatal("supported input missing from snapshot", key)
		}
		input[key] = "private-changed-after-snapshot"
	}
	if err := os.WriteFile(path, []byte("KEY='private-malformed-replacement"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, role := range []string{API, Worker} {
		cfg, err := settings.Runtime(role)
		if err != nil || !reflect.DeepEqual(cfg, wantRuntime[role]) {
			t.Fatal("runtime config reread or lost an input", err)
		}
	}
	if pins, err := settings.ImportPins(); err != nil || pins != wantPins {
		t.Fatal("pin config reread environment/file", err)
	}
	for _, count := range calls {
		if count != 1 {
			t.Fatal("typed consumer repeated a process lookup")
		}
	}
}

func TestSettingsPreserveExplicitEmptyAndUnusedPinInputs(t *testing.T) {
	input := pinValues(t)
	input["TRADING_REVIEW_DATABASE_URL"] = "private-runtime-db"
	input["TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256"] = ""
	path := envFile(t, "TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256="+strings.Repeat("b", 64)+"\n")
	settings, err := ReadSettings(path, values(input))
	if err != nil {
		t.Fatal(err)
	}
	input["TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256"] = strings.Repeat("a", 64)
	if _, err := settings.Runtime(API); err != nil {
		t.Fatal("unused pin values became runtime requirements", err)
	}
	if pins, err := settings.ImportPins(); err == nil || pins != (ImportPins{}) {
		t.Fatal("explicit empty snapshot used a file/new process fallback")
	}

	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("configured", "settings", settings)
	if strings.Contains(output.String(), "private-") || strings.Contains(output.String(), strings.Repeat("b", 64)) {
		t.Fatal("snapshot logging exposed values")
	}
}

func TestSettingsMissingFileAndZeroValueDoNotInventRequiredInputs(t *testing.T) {
	settings, err := ReadSettings(filepath.Join(t.TempDir(), "missing.env"), values(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, settings := range []Settings{settings, {}} {
		if _, err := settings.Runtime(API); err == nil {
			t.Fatal("missing DB acquired a default")
		}
		if _, err := settings.ImportPins(); err == nil {
			t.Fatal("missing approval acquired a default")
		}
	}
}
