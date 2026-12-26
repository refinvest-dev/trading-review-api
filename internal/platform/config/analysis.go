package config

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

const defaultAnalysisPreparationTimeout = time.Hour

// AnalysisAdmission is read only for an explicitly composed Analysis admission. Loading runtime
// Config does not load it or enable a route or Worker.
type AnalysisAdmission struct {
	// VersionSetFile holds the one approved analyticsVersionSet as JSON.
	VersionSetFile          string
	TimezoneDatabaseVersion string
	// PreparationTimeout is pinned on each Run at admission (ADR-102).
	PreparationTimeout time.Duration
	// MaxTrades is the most trades an analysis period may have (ADR-107).
	MaxTrades int64
}

// LogValue omits the path and the version values.
func (c AnalysisAdmission) LogValue() slog.Value {
	return slog.StringValue("analysis_admission")
}

// LoadAnalysisAdmission requires the VersionSet file, tzdb version and trade limit, with no inferred default. The
// preparation timeout defaults to one hour.
func LoadAnalysisAdmission(lookup func(string) (string, bool)) (AnalysisAdmission, error) {
	if lookup == nil {
		return AnalysisAdmission{}, fmt.Errorf("environment lookup required")
	}

	c := AnalysisAdmission{PreparationTimeout: defaultAnalysisPreparationTimeout}
	for _, item := range []struct {
		key    string
		target *string
	}{
		{"TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE", &c.VersionSetFile},
		{"TRADING_REVIEW_ANALYSIS_TIMEZONE_DATABASE_VERSION", &c.TimezoneDatabaseVersion},
	} {
		value, present := lookup(item.key)
		if !present || strings.TrimSpace(value) == "" {
			return AnalysisAdmission{}, fmt.Errorf("missing %s", item.key)
		}
		*item.target = strings.TrimSpace(value)
	}
	if !normalizedLocalPath(c.VersionSetFile) {
		return AnalysisAdmission{}, fmt.Errorf("invalid TRADING_REVIEW_ANALYSIS_VERSION_SET_FILE")
	}

	const limit = "TRADING_REVIEW_ANALYSIS_MAX_TRADES"
	raw, present := lookup(limit)
	if !present || strings.TrimSpace(raw) == "" {
		return AnalysisAdmission{}, fmt.Errorf("missing %s", limit)
	}
	trades, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || trades <= 0 {
		return AnalysisAdmission{}, fmt.Errorf("invalid %s", limit)
	}
	c.MaxTrades = trades

	const key = "TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT"
	if raw, present := lookup(key); present {
		timeout, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil || timeout <= 0 {
			return AnalysisAdmission{}, fmt.Errorf("invalid %s", key)
		}
		c.PreparationTimeout = timeout
	}

	return c, nil
}
