package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWorkerRawRecoveryRequiresExplicitMode(t *testing.T) {
	values := map[string]string{
		"TRADING_REVIEW_DATABASE_URL":            "fixture",
		"TRADING_REVIEW_RAW_RECOVERY_ROOT":       t.TempDir(),
		"TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID": "00000000-0000-4000-8000-000000000010",
	}
	lookup := func(key string) (string, bool) { value, ok := values[key]; return value, ok }
	standby, err := Load(Worker, lookup)
	if err != nil || standby.RawRecovery != nil {
		t.Fatalf("storage settings enabled the Worker without its mode: %v", err)
	}

	values["TRADING_REVIEW_WORKER_MODE"] = "raw-upload-recovery"
	settings, err := ReadSettings(filepath.Join(t.TempDir(), ".env"), lookup)
	if err != nil {
		t.Fatal(err)
	}
	values["TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE"] = "invalid-after-snapshot"
	cfg, err := settings.Runtime(Worker)
	if err != nil || cfg.RawRecovery == nil || cfg.RawRecovery.BatchSize != 20 ||
		cfg.RawRecovery.Interval != time.Minute || cfg.RawRecovery.BatchTimeout != 10*time.Second {
		t.Fatalf("fixed settings did not prepare the recovery mode: %v", err)
	}
	api, err := Load(API, lookup)
	if err != nil || api.RawRecovery != nil {
		t.Fatalf("Worker mode affected the API: %v", err)
	}
	if _, err := Load(Worker, lookup); err == nil {
		t.Fatal("invalid batch limit was accepted")
	}
	values["TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE"] = "20"
	values["TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID"] = ""
	if _, err := Load(Worker, lookup); err == nil {
		t.Fatal("partial recovery configuration was accepted")
	}
}
