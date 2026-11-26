package config

import (
	"path/filepath"
	"testing"
)

func TestOwnerQueryModeRequiresAnExplicitCompleteSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	for _, tc := range []struct {
		mode, file string
		valid      bool
	}{
		{HealthOnly, "", true},
		{OwnerQuery, path, true},
		{HealthOnly, path, false},
		{OwnerQuery, "", false},
		{"", path, false},
		{"all", path, false},
		{OwnerQuery, "relative.json", false},
	} {
		input := map[string]string{"TRADING_REVIEW_DATABASE_URL": "postgres://local/fixture",
			"TRADING_REVIEW_API_MODE": tc.mode, "TRADING_REVIEW_OWNER_QUERY_FILE": tc.file}
		cfg, err := Load(API, values(input))
		if (err == nil) != tc.valid {
			t.Fatalf("unexpected API mode validation: mode=%q", tc.mode)
		}
		if err == nil && (cfg.APIMode != tc.mode || cfg.OwnerQueryFile != tc.file) {
			t.Fatal("explicit selection lost")
		}
	}
}

func TestWorkerDoesNotActivateAPICapabilitiesFromSharedSettings(t *testing.T) {
	input := map[string]string{"TRADING_REVIEW_DATABASE_URL": "postgres://local/fixture",
		"TRADING_REVIEW_API_MODE": OwnerQuery, "TRADING_REVIEW_OWNER_QUERY_FILE": "private-invalid-for-api"}
	cfg, err := Load(Worker, values(input))
	if err != nil || cfg.APIMode != HealthOnly || cfg.OwnerQueryFile != "" {
		t.Fatal("Worker inherited API capability settings")
	}
}

func TestOwnerQuerySettingsFreezeProcessInputsWithoutReopeningFiles(t *testing.T) {
	input := map[string]string{"TRADING_REVIEW_DATABASE_URL": "postgres://local/fixture",
		"TRADING_REVIEW_API_MODE": OwnerQuery, "TRADING_REVIEW_OWNER_QUERY_FILE": filepath.Join(t.TempDir(), "private.json")}
	calls := map[string]int{}
	settings, err := ReadSettings(filepath.Join(t.TempDir(), "missing.env"), func(key string) (string, bool) {
		calls[key]++
		return values(input)(key)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := input["TRADING_REVIEW_OWNER_QUERY_FILE"]
	input["TRADING_REVIEW_API_MODE"] = HealthOnly
	input["TRADING_REVIEW_OWNER_QUERY_FILE"] = "changed"
	cfg, err := settings.Runtime(API)
	if err != nil || cfg.APIMode != OwnerQuery || cfg.OwnerQueryFile != want ||
		calls["TRADING_REVIEW_API_MODE"] != 1 || calls["TRADING_REVIEW_OWNER_QUERY_FILE"] != 1 {
		t.Fatal("API capability reread mutable startup inputs")
	}
}
