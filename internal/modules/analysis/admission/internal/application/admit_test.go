package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/admission/internal/port"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/admission"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

func approvedSet(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/analysis-admission-keys-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		AnalyticsVersionSet struct {
			Value json.RawMessage `json:"value"`
		} `json:"analyticsVersionSet"`
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	return vector.AnalyticsVersionSet.Value
}

func dependencies(t *testing.T) Dependencies {
	return Dependencies{
		WithTx: func(context.Context, func(context.Context, port.Store, record.LockSource) error) error {
			t.Fatal("a refused request opened a transaction")
			return nil
		},
		NextRunID: func(context.Context) (int64, error) {
			t.Fatal("a refused request issued an ID")
			return 0, nil
		},
		Now: time.Now,
	}
}

func TestApprovedSettingsAreCheckedOnce(t *testing.T) {
	set := approvedSet(t)
	valid := Settings{VersionSet: set, TimezoneDatabaseVersion: "2025a", PreparationTimeout: time.Hour}
	if _, err := New(dependencies(t), valid); err != nil {
		t.Fatal(err)
	}

	// The context Analytics vector keeps a placeholder hash, which no catalog may register.
	placeholder := bytes.Replace(set, []byte("77d20915f6440914bc08e38b86649ca3e3eef9cb197c1f1086fe8d10d714672d"),
		bytes.Repeat([]byte("2"), 64), 1)
	for name, change := range map[string]func(*Settings){
		"declared hash": func(s *Settings) { s.VersionSet = placeholder },
		"version set":   func(s *Settings) { s.VersionSet = []byte(`{}`) },
		"tzdb":          func(s *Settings) { s.TimezoneDatabaseVersion = "" },
		"long tzdb":     func(s *Settings) { s.TimezoneDatabaseVersion = string(bytes.Repeat([]byte("a"), 201)) },
		"timeout":       func(s *Settings) { s.PreparationTimeout = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			settings := valid
			change(&settings)
			if _, err := New(dependencies(t), settings); !errors.Is(err, ErrSettings) {
				t.Fatal(err)
			}
		})
	}
}

// configStartingAt is an otherwise valid requested config.
func configStartingAt(start string) []byte {
	return []byte(`{"schemaVersion":1,"analysisPeriod":{"startInclusive":"` + start +
		`","endExclusive":"2025-02-01T00:00:00Z"},"reviewTimezone":"UTC","outcomeBasis":"NET_TRADING_PNL",` +
		`"fundingTreatment":"EXCLUDED","eligibleReviewUnitPolicy":"COMPLETE_AND_RECONCILED_ONLY",` +
		`"reversalTreatment":"SEPARATE","reentryWindow":"PT30M",` +
		`"baselinePolicy":"PRIOR_PERIOD_SAME_INSTRUMENT_DIRECTION",` +
		`"metricMinimums":{"reentryEligibleLosses":1,"exposurePairs":2,"priorBaselineEpisodes":3,` +
		`"holdingWins":2,"holdingLosses":2},"findingMinimums":{"reentryEligibleLosses":5,"exposurePairs":5,` +
		`"holdingWins":5,"holdingLosses":5}}`)
}

// reconfigured states a config that differs from a valid one in one place.
func reconfigured(old, new string) func(*contract.Command) {
	return func(c *contract.Command) {
		c.AnalysisConfig = bytes.Replace(configStartingAt("2025-01-01T00:00:00Z"), []byte(old), []byte(new), 1)
	}
}

func TestMalformedRequestsStopBeforeTheTransaction(t *testing.T) {
	service, err := New(dependencies(t),
		Settings{VersionSet: approvedSet(t), TimezoneDatabaseVersion: "2025a", PreparationTimeout: time.Hour})
	if err != nil {
		t.Fatal(err)
	}

	valid := contract.Command{OwnerID: 1, MemberRevision: 1, RevisionID: "revision", Key: "key",
		AnalysisConfig: []byte(`{}`)}
	for name, tc := range map[string]struct {
		change func(*contract.Command)
		want   error
	}{
		"owner":                   {func(c *contract.Command) { c.OwnerID = 0 }, contract.ErrInvalidArgument},
		"revision":                {func(c *contract.Command) { c.RevisionID = "" }, contract.ErrInvalidArgument},
		"authority":               {func(c *contract.Command) { c.MemberRevision = 0 }, contract.ErrAuthorityUnavailable},
		"key":                     {func(c *contract.Command) { c.Key = "a key" }, contract.ErrInvalidKey},
		"version set":             {func(c *contract.Command) { c.VersionSet = []byte(`{}`) }, contract.ErrInvalidArgument},
		"config missing property": {reconfigured(`"reviewTimezone":"UTC",`, ``), contract.ErrInvalidArgument},
		"config extra property":   {reconfigured(`{"schemaVersion"`, `{"extra":1,"schemaVersion"`), contract.ErrInvalidArgument},
		"config other type":       {reconfigured(`"holdingWins":2`, `"holdingWins":"2"`), contract.ErrInvalidArgument},
		"config fraction":         {reconfigured(`"holdingWins":2`, `"holdingWins":2.5`), contract.ErrInvalidArgument},
		"config null":             {reconfigured(`"reviewTimezone":"UTC"`, `"reviewTimezone":null`), contract.ErrInvalidArgument},
		"config omitted":          {func(c *contract.Command) { c.AnalysisConfig = nil }, contract.ErrInvalidArgument},
		"config value":            {reconfigured(`"holdingWins":2`, `"holdingWins":0`), contract.ErrInvalidConfig},
		"period notation": {func(c *contract.Command) { c.AnalysisConfig = configStartingAt("2025-01-01T00:00:00") },
			contract.ErrInvalidArgument},
		"period precision": {func(c *contract.Command) {
			c.AnalysisConfig = configStartingAt("2025-01-01T00:00:00.1234567Z")
		}, contract.ErrInvalidConfig},
	} {
		t.Run(name, func(t *testing.T) {
			command := valid
			tc.change(&command)
			if _, err := service.Admit(context.Background(), command); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}
