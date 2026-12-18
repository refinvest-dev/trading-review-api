package config

import (
	"maps"
	"path/filepath"
	"testing"
	"time"
)

func TestNormalizationWorkerModeRequiresItsSettings(t *testing.T) {
	root := t.TempDir()
	valid := map[string]string{
		"TRADING_REVIEW_DATABASE_URL":                    "postgres://localhost/refinvest_integration",
		"TRADING_REVIEW_WORKER_MODE":                     "normalization",
		"TRADING_REVIEW_NORMALIZATION_WORKSPACE_ROOT":    root,
		"TRADING_REVIEW_NORMALIZATION_RAW_ROOT":          root,
		"TRADING_REVIEW_NORMALIZATION_STORAGE_ID":        "store-1",
		"TRADING_REVIEW_NORMALIZATION_KEY_FILE":          filepath.Join(root, "key"),
		"TRADING_REVIEW_NORMALIZATION_KEY_VERSION":       "k1",
		"TRADING_REVIEW_NORMALIZATION_GRANT_SECRET_FILE": filepath.Join(root, "secret"),
		"TRADING_REVIEW_NORMALIZATION_GRANT_BASE_URL":    "https://trading-review.test",
		"TRADING_REVIEW_NORMALIZATION_COMPUTE_ORIGIN":    "https://compute.test",
		"REFINVEST_INTERNAL_API_KEY":                     "local-fixture-key",
	}
	load := func(values map[string]string) (Config, error) {
		return Load(Worker, func(key string) (string, bool) {
			value, present := values[key]
			return value, present
		})
	}

	cfg, err := load(valid)
	if err != nil || cfg.Normalization == nil || cfg.Normalization.Lease != time.Minute ||
		cfg.Normalization.ResultLease != 15*time.Minute {
		t.Fatal(err, cfg.Normalization)
	}
	for name, change := range map[string][2]string{
		"missing workspace": {"TRADING_REVIEW_NORMALIZATION_WORKSPACE_ROOT", ""},
		"relative key":      {"TRADING_REVIEW_NORMALIZATION_KEY_FILE", "key"},
		"missing secret":    {"TRADING_REVIEW_NORMALIZATION_GRANT_SECRET_FILE", ""},
		"missing origin":    {"TRADING_REVIEW_NORMALIZATION_COMPUTE_ORIGIN", ""},
		"credential":        {"REFINVEST_INTERNAL_API_KEY", "has space"},
		"short lease":       {"TRADING_REVIEW_NORMALIZATION_LEASE", "59s"},
		"short result":      {"TRADING_REVIEW_NORMALIZATION_RESULT_LEASE", "14m"},
		"small pool":        {"TRADING_REVIEW_DB_MAX_CONNS", "5"},
	} {
		values := maps.Clone(valid)
		values[change[0]] = change[1]
		if _, err := load(values); err == nil {
			t.Error("accepted", name)
		}
	}

	// The mode is opt-in: the same settings without it leave the Worker in standby.
	values := maps.Clone(valid)
	delete(values, "TRADING_REVIEW_WORKER_MODE")
	if cfg, err := load(values); err != nil || cfg.Normalization != nil {
		t.Fatal("standby:", err)
	}
}
