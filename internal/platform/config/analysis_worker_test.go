package config

import (
	"maps"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAnalysisWorkerModeRequiresItsSettings(t *testing.T) {
	root := t.TempDir()
	const prefix = "TRADING_REVIEW_ANALYSIS_WORKER_"
	valid := map[string]string{
		"TRADING_REVIEW_DATABASE_URL": "postgres://localhost/refinvest_integration",
		"TRADING_REVIEW_WORKER_MODE":  "analysis",
		prefix + "INPUT_ROOT":         root,
		prefix + "WORKSPACE_ROOT":     root,
		prefix + "KEY_FILE":           filepath.Join(root, "key"),
		prefix + "KEY_VERSION":        "input-v1",
		prefix + "GRANT_SECRET_FILE":  filepath.Join(root, "secret"),
		prefix + "GRANT_BASE_URL":     "https://trading-review.test",
		prefix + "COMPUTE_ORIGIN":     "https://compute.test",
		prefix + "SNOWFLAKE_NODE":     "41",
		"REFINVEST_INTERNAL_API_KEY":  "local-fixture-key",
	}
	load := func(values map[string]string) (Config, error) {
		return Load(Worker, func(key string) (string, bool) {
			value, present := values[key]
			return value, present
		})
	}

	cfg, err := load(valid)
	if err != nil || cfg.Analysis == nil {
		t.Fatal(err)
	}
	got := *cfg.Analysis
	if got.RequestTimeout != 20*time.Second || got.PrepareLease != 15*time.Minute || got.SubmitLease != time.Minute ||
		got.Interval != 5*time.Second || got.SweepInterval != time.Hour || got.MaxInputBytes != 100<<20 ||
		got.PollLease != time.Minute || got.PollInterval != 5*time.Second || got.ResultLease != 15*time.Minute ||
		got.TransferTimeout != 5*time.Minute || got.SnowflakeNode != 41 || got.MaxPayloadBytes != 100<<20 || got.PrepareConcurrency != 1 || got.SubmitConcurrency != 1 {
		t.Fatalf("defaults %+v", got)
	}

	for name, change := range map[string][2]string{
		"missing input root": {prefix + "INPUT_ROOT", ""},
		"relative workspace": {prefix + "WORKSPACE_ROOT", "data"},
		"relative key":       {prefix + "KEY_FILE", "key"},
		"missing version":    {prefix + "KEY_VERSION", ""},
		"missing secret":     {prefix + "GRANT_SECRET_FILE", ""},
		"missing grant URL":  {prefix + "GRANT_BASE_URL", ""},
		"missing origin":     {prefix + "COMPUTE_ORIGIN", ""},
		"relative CA":        {prefix + "COMPUTE_CA_FILE", "ca.pem"},
		"credential":         {"REFINVEST_INTERNAL_API_KEY", "has space"},
		"short prepare":      {prefix + "PREPARE_LEASE", "59s"},
		"short submit":       {prefix + "SUBMIT_LEASE", "59s"},
		"short poll":         {prefix + "POLL_LEASE", "59s"},
		"no poll interval":   {prefix + "POLL_INTERVAL", "0s"},
		"short result":       {prefix + "RESULT_LEASE", "9m"},
		"short transfer":     {prefix + "TRANSFER_TIMEOUT", "19s"},
		"long request":       {prefix + "REQUEST_TIMEOUT", "31s"},
		"no node":            {prefix + "SNOWFLAKE_NODE", ""},
		"node out of range":  {prefix + "SNOWFLAKE_NODE", "1024"},
		"no interval":        {prefix + "INTERVAL", "0s"},
		"rare sweep":         {prefix + "SWEEP_INTERVAL", "13h"},
		"no input limit":     {prefix + "MAX_INPUT_BYTES", "0"},
		"over Compute":       {prefix + "MAX_INPUT_BYTES", "536870913"},
		"no payload limit":   {prefix + "MAX_PAYLOAD_BYTES", "-1"},
		"no preparation":     {prefix + "PREPARE_CONCURRENCY", "0"},
		"many submissions":   {prefix + "SUBMIT_CONCURRENCY", "17"},
		"small pool":         {"TRADING_REVIEW_DB_MAX_CONNS", "8"},
		"unknown mode":       {"TRADING_REVIEW_WORKER_MODE", "analysis-runs"},
	} {
		values := maps.Clone(valid)
		values[change[0]] = change[1]
		if _, err := load(values); err == nil {
			t.Error("accepted", name)
		}
	}

	// The mode is opt-in: the same settings without it leave the Worker in standby, and the API reads none.
	values := maps.Clone(valid)
	delete(values, "TRADING_REVIEW_WORKER_MODE")
	if cfg, err := load(values); err != nil || cfg.Analysis != nil {
		t.Fatal("standby:", err)
	}
	api, err := Load(API, func(key string) (string, bool) {
		value, present := valid[key]
		return value, present
	})
	if err != nil || api.Analysis != nil || api.APIMode != HealthOnly {
		t.Fatal("API:", err)
	}

	// Every key the mode reads is part of the startup snapshot.
	full := maps.Clone(valid)
	for name, value := range map[string]string{
		"COMPUTE_CA_FILE": filepath.Join(root, "ca.pem"), "REQUEST_TIMEOUT": "3s", "PREPARE_LEASE": "2m",
		"SUBMIT_LEASE": "30s", "INTERVAL": "40ms", "SWEEP_INTERVAL": "2h", "MAX_INPUT_BYTES": "1024",
		"MAX_PAYLOAD_BYTES": "2048", "PREPARE_CONCURRENCY": "2", "SUBMIT_CONCURRENCY": "1", "POLL_LEASE": "10s",
		"POLL_INTERVAL": "7s", "RESULT_LEASE": "6m", "TRANSFER_TIMEOUT": "2m", "SNOWFLAKE_NODE": "0",
	} {
		full[prefix+name] = value
	}
	want, err := load(full)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := ReadSettings(filepath.Join(root, "missing.env"), func(key string) (string, bool) {
		value, present := full[key]
		return value, present
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := settings.Runtime(Worker)
	if err != nil || !reflect.DeepEqual(snapshot, want) {
		t.Fatal("snapshot lost a setting", err)
	}
}
