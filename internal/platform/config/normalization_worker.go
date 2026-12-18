package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const normalizationPrefix = "TRADING_REVIEW_NORMALIZATION_"

// minNormalizationConns leaves one connection for each job and the one the dispatch transition fence holds.
const minNormalizationConns = 6

// NormalizationWorker configures the mode that runs admitted Normalization Runs. WorkspaceRoot is the Run
// workspace deletion also purges. The raw store, key and grant settings must match the API process that serves
// the grants.
type NormalizationWorker struct {
	WorkspaceRoot, RawRoot, StorageID        string
	KeyFile, KeyVersion                      string
	GrantSecretFile, GrantBaseURL            string
	ComputeOrigin, ComputeCAFile, ComputeKey string
	RequestTimeout, Lease, ResultLease       time.Duration
	// Interval is the idle wait of each job; PollInterval is the wait between two polls of one Compute job.
	Interval, PollInterval time.Duration
}

func loadNormalizationWorker(get func(key, fallback string) string) (*NormalizationWorker, error) {
	value := func(name string) string { return get(normalizationPrefix+name, "") }
	c := &NormalizationWorker{
		WorkspaceRoot: value("WORKSPACE_ROOT"), RawRoot: value("RAW_ROOT"), StorageID: value("STORAGE_ID"),
		KeyFile: value("KEY_FILE"), KeyVersion: value("KEY_VERSION"),
		GrantSecretFile: value("GRANT_SECRET_FILE"), GrantBaseURL: value("GRANT_BASE_URL"),
		ComputeOrigin: value("COMPUTE_ORIGIN"), ComputeCAFile: value("COMPUTE_CA_FILE"),
		ComputeKey: get("REFINVEST_INTERNAL_API_KEY", ""),
	}
	// The defaults are the values observed in Core; they have not been measured for this Worker.
	for _, item := range []struct {
		name, fallback string
		value          *time.Duration
	}{
		{"REQUEST_TIMEOUT", "20s", &c.RequestTimeout},
		{"LEASE", "1m", &c.Lease},
		{"RESULT_LEASE", "15m", &c.ResultLease},
		{"INTERVAL", "5s", &c.Interval},
		{"POLL_INTERVAL", "5s", &c.PollInterval},
	} {
		parsed, err := time.ParseDuration(get(normalizationPrefix+item.name, item.fallback))
		if err != nil {
			return nil, fmt.Errorf("invalid %s%s", normalizationPrefix, item.name)
		}
		*item.value = parsed
	}

	return c, c.validate()
}

func (c NormalizationWorker) validate() error {
	for _, path := range []string{c.WorkspaceRoot, c.RawRoot, c.KeyFile, c.GrantSecretFile} {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("normalization worker requires absolute storage, key and secret paths")
		}
	}
	if c.ComputeCAFile != "" && !filepath.IsAbs(c.ComputeCAFile) {
		return fmt.Errorf("normalization worker requires an absolute Compute CA path")
	}
	if c.StorageID == "" || c.KeyVersion == "" || utf8.RuneCountInString(c.KeyVersion) > 80 ||
		c.GrantBaseURL == "" || c.ComputeOrigin == "" {
		return fmt.Errorf("normalization worker requires storage, key, grant and Compute identity")
	}
	if len(c.ComputeKey) == 0 || len(c.ComputeKey) > 512 ||
		strings.ContainsFunc(c.ComputeKey, func(r rune) bool { return r < '!' || r > '~' }) {
		return fmt.Errorf("invalid normalization worker Compute credential")
	}
	// The multiples are the number of outside calls one claim may make before it records its outcome.
	if c.RequestTimeout < time.Millisecond || c.RequestTimeout > 5*time.Minute ||
		c.Lease < 3*c.RequestTimeout || c.ResultLease < 45*c.RequestTimeout ||
		c.Lease%time.Millisecond != 0 || c.ResultLease%time.Millisecond != 0 ||
		c.Interval < time.Millisecond || c.PollInterval < time.Millisecond {
		return fmt.Errorf("invalid normalization worker timing")
	}

	return nil
}
