package config

import (
	"strings"
	"testing"
	"time"
)

type workerMode struct {
	name           string
	enable, damage func(*Config)
}

// workerModes lists each Worker mode with valid settings and with one of them missing.
func workerModes(root string) []workerMode {
	deletion := func() *DeletionWorker {
		return &DeletionWorker{
			CoreRawRoot: root, GoRawRoot: root, StorageID: "store-1", CoreWorkspaceRoot: root, RevisionRoot: root,
			AnalysisInputRoot: root, CoreResultTempRoots: []string{root},
			ComputeOrigin: "https://compute.test", ComputeKey: "local-fixture-key",
			PollInterval: time.Second, TickTimeout: 20 * time.Second, Lease: time.Minute, ComputeTimeout: 5 * time.Second,
		}
	}

	return []workerMode{
		{"raw-upload-recovery", func(c *Config) {
			c.RawRecovery = &RawRecovery{
				Root: root, StorageID: "store-1", Interval: time.Minute, BatchTimeout: time.Second, BatchSize: 1,
			}
		}, func(c *Config) { c.RawRecovery.StorageID = "" }},
		{"book-deletion", func(c *Config) { c.BookDeletion = deletion() },
			func(c *Config) { c.BookDeletion.StorageID = "" }},
		{"account-deletion", func(c *Config) { c.AccountDeletion = deletion() },
			func(c *Config) { c.AccountDeletion.StorageID = "" }},
		{"raw-artifact-deletion", func(c *Config) {
			c.RawArtifactDelete = deletion()
			c.RawArtifactDelete.RevisionRoot, c.RawArtifactDelete.AnalysisInputRoot = "", ""
			c.RawArtifactDelete.CoreResultTempRoots = nil
		}, func(c *Config) { c.RawArtifactDelete.StorageID = "" }},
		{"import-session-deletion", func(c *Config) { c.SessionDeletion = deletion() },
			func(c *Config) { c.SessionDeletion.StorageID = "" }},
		{"normalization", func(c *Config) {
			c.Normalization = &NormalizationWorker{
				WorkspaceRoot: root, RawRoot: root, StorageID: "store-1", KeyFile: root, KeyVersion: "k1",
				GrantSecretFile: root, GrantBaseURL: "https://trading-review.test",
				ComputeOrigin: "https://compute.test", ComputeKey: "local-fixture-key",
				RequestTimeout: time.Second, Lease: time.Minute, ResultLease: time.Minute,
				Interval: time.Second, PollInterval: time.Second,
			}
		}, func(c *Config) { c.Normalization.StorageID = "" }},
		{"analysis", func(c *Config) {
			c.Analysis = &AnalysisWorker{
				InputRoot: root, WorkspaceRoot: root, KeyFile: root, KeyVersion: "k1",
				GrantSecretFile: root, GrantBaseURL: "https://trading-review.test",
				ComputeOrigin: "https://compute.test", ComputeKey: "local-fixture-key",
				RequestTimeout: time.Second, PrepareLease: time.Minute, SubmitLease: time.Minute, PollLease: time.Minute,
				ResultLease: time.Minute, TransferTimeout: time.Second, PollInterval: time.Second,
				Interval: time.Second, SweepInterval: time.Hour, MaxInputBytes: 1, MaxPayloadBytes: 1,
				PrepareConcurrency: 1, SubmitConcurrency: 1,
			}
		}, func(c *Config) { c.Analysis.KeyVersion = "" }},
	}
}

// standbyConfig is valid for either role until a test changes it.
func standbyConfig(t *testing.T, role string) Config {
	t.Helper()
	c, err := Load(role, values(map[string]string{"TRADING_REVIEW_DATABASE_URL": "fixture"}))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Load selects one mode itself, so only a Config built in code can hold a combination.
func TestValidateAcceptsOneWorkerModeAndNoneForTheAPI(t *testing.T) {
	modes := workerModes(t.TempDir())
	for _, role := range []string{API, Worker} {
		standby := standbyConfig(t, role)
		for set := range 1 << len(modes) {
			c := standby
			var enabled []string
			for i, mode := range modes {
				if set&(1<<i) != 0 {
					mode.enable(&c)
					enabled = append(enabled, mode.name)
				}
			}

			allowed := len(enabled) == 0 || role == Worker && len(enabled) == 1
			if err := c.Validate(); (err == nil) != allowed {
				t.Errorf("%s with [%s]: %v", role, strings.Join(enabled, " "), err)
			}
		}
	}
}

func TestValidateChecksTheSettingsOfEachWorkerMode(t *testing.T) {
	for _, mode := range workerModes(t.TempDir()) {
		c := standbyConfig(t, Worker)
		mode.enable(&c)
		if err := c.Validate(); err != nil {
			t.Errorf("%s: %v", mode.name, err)
		}
		mode.damage(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s was accepted without a required setting", mode.name)
		}
	}
}

func TestValidateRequiresAKnownRole(t *testing.T) {
	for _, role := range []string{"", "scheduler", "API"} {
		c := standbyConfig(t, API)
		c.Role = role
		if err := c.Validate(); err == nil {
			t.Errorf("role %q was accepted", role)
		}
	}
}

func TestValidateRequiresPositiveTimeouts(t *testing.T) {
	for name, timeout := range map[string]func(*Config) *time.Duration{
		"startup":     func(c *Config) *time.Duration { return &c.StartupTimeout },
		"probe":       func(c *Config) *time.Duration { return &c.ProbeTimeout },
		"cleanup":     func(c *Config) *time.Duration { return &c.CleanupTimeout },
		"read header": func(c *Config) *time.Duration { return &c.ReadHeaderTimeout },
		"write":       func(c *Config) *time.Duration { return &c.WriteTimeout },
		"idle":        func(c *Config) *time.Duration { return &c.IdleTimeout },
		"drain":       func(c *Config) *time.Duration { return &c.DrainTimeout },
		"force join":  func(c *Config) *time.Duration { return &c.ForceJoinTimeout },
	} {
		for _, value := range []time.Duration{0, -time.Nanosecond} {
			c := standbyConfig(t, Worker)
			*timeout(&c) = value
			if err := c.Validate(); err == nil {
				t.Errorf("%s timeout %s was accepted", name, value)
			}
		}
	}
}
