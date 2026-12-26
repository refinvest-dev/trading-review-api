package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAnalysisAdmissionSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "version-set.json")
	input := map[string]string{
		"TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE":          file,
		"TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION": "2025a",
		"TRADING_REVIEW_ANALYSIS_MAX_TRADES":                "2500",
	}
	got, err := LoadAnalysisAdmission(values(input))
	if err != nil || got != (AnalysisAdmission{
		VersionSetFile: file, TimezoneDatabaseVersion: "2025a", PreparationTimeout: time.Hour, MaxTrades: 2500,
	}) {
		t.Fatalf("settings with the default timeout: %+v, %v", got, err)
	}

	input["TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT"] = "30m"
	settings, err := ReadSettings(filepath.Join(t.TempDir(), "absent.env"), values(input))
	if err != nil {
		t.Fatal(err)
	}
	if got, err = settings.AnalysisAdmission(); err != nil || got.PreparationTimeout != 30*time.Minute ||
		got.MaxTrades != 2500 {
		t.Fatalf("settings from the startup snapshot: %+v, %v", got, err)
	}

	for name, change := range map[string][2]string{
		"missing file":     {"TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE", ""},
		"relative file":    {"TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE", "version-set.json"},
		"missing tzdb":     {"TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION", " "},
		"zero timeout":     {"TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT", "0s"},
		"missing limit":    {"TRADING_REVIEW_ANALYSIS_MAX_TRADES", " "},
		"zero limit":       {"TRADING_REVIEW_ANALYSIS_MAX_TRADES", "0"},
		"unparsed limit":   {"TRADING_REVIEW_ANALYSIS_MAX_TRADES", "2,500"},
		"unparsed timeout": {"TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT", "1 hour"},
	} {
		t.Run(name, func(t *testing.T) {
			broken := map[string]string{}
			for key, value := range input {
				broken[key] = value
			}
			broken[change[0]] = change[1]
			if got, err := LoadAnalysisAdmission(values(broken)); err == nil {
				t.Fatalf("accepted %+v", got)
			}
		})
	}
}
