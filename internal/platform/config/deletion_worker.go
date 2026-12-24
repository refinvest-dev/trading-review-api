package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	bookDeletePrefix    = "TRADING_REVIEW_BOOK_DELETE_"
	accountDeletePrefix = "TRADING_REVIEW_ACCOUNT_DELETE_"
	rawArtifactPrefix   = "TRADING_REVIEW_RAW_ARTIFACT_DELETE_"
	sessionDeletePrefix = "TRADING_REVIEW_IMPORT_SESSION_DELETE_"
)

type DeletionWorker struct {
	CoreRawRoot, GoRawRoot, StorageID string
	CoreWorkspaceRoot, RevisionRoot   string
	AnalysisInputRoot                 string
	CoreResultTempRoots               []string
	ComputeOrigin, ComputeCAFile      string
	ComputeKey                        string
	PollInterval, TickTimeout, Lease  time.Duration
	ComputeTimeout                    time.Duration
}

// loadDeletionWorker reads one deletion mode. The Raw-only mode has no Revision
// store or Core JVM temp roots to purge, so it neither reads nor requires them.
func loadDeletionWorker(get func(key, fallback string) string, prefix string) (*DeletionWorker, error) {
	return readDeletionWorker(get, prefix, false)
}

func loadRawArtifactDeletionWorker(get func(key, fallback string) string) (*DeletionWorker, error) {
	return readDeletionWorker(get, rawArtifactPrefix, true)
}

func readDeletionWorker(get func(key, fallback string) string, prefix string, rawOnly bool) (*DeletionWorker, error) {
	c := &DeletionWorker{
		CoreRawRoot:       get(prefix+"CORE_RAW_ROOT", ""),
		GoRawRoot:         get(prefix+"GO_RAW_ROOT", ""),
		StorageID:         get(prefix+"STORAGE_ID", ""),
		CoreWorkspaceRoot: get(prefix+"CORE_WORKSPACE_ROOT", ""),
		ComputeOrigin:     get(prefix+"COMPUTE_ORIGIN", ""),
		ComputeCAFile:     get(prefix+"COMPUTE_CA_FILE", ""),
		ComputeKey:        get("REFINVEST_INTERNAL_API_KEY", ""),
	}
	if !rawOnly {
		c.RevisionRoot = get(prefix+"REVISION_ROOT", "")
		c.AnalysisInputRoot = get(prefix+"ANALYSIS_INPUT_ROOT", "")
		for _, path := range strings.Split(get(prefix+"CORE_TEMP_ROOTS", ""), ",") {
			c.CoreResultTempRoots = append(c.CoreResultTempRoots, strings.TrimSpace(path))
		}
	}
	for _, item := range []struct {
		name, fallback string
		value          *time.Duration
	}{
		{"POLL_INTERVAL", "1s", &c.PollInterval},
		{"TICK_TIMEOUT", "20s", &c.TickTimeout},
		{"LEASE", "1m", &c.Lease},
		{"COMPUTE_TIMEOUT", "5s", &c.ComputeTimeout},
	} {
		key := prefix + item.name
		parsed, err := time.ParseDuration(get(key, item.fallback))
		if err != nil {
			return nil, fmt.Errorf("invalid %s", key)
		}
		*item.value = parsed
	}

	if rawOnly {
		return c, c.validateRawArtifact()
	}
	return c, c.validate()
}

func (c DeletionWorker) validate() error {
	if len(c.CoreResultTempRoots) == 0 || !filepath.IsAbs(c.RevisionRoot) || !filepath.IsAbs(c.AnalysisInputRoot) {
		return fmt.Errorf("deletion worker requires existing storage roots and identity")
	}
	for _, root := range c.CoreResultTempRoots {
		if !filepath.IsAbs(root) {
			return fmt.Errorf("deletion worker requires absolute Core temp roots")
		}
	}

	return c.validateShared()
}

// validateRawArtifact checks the roots and Compute client that a Raw-only
// request needs. The legacy Revision and temp roots belong to Book deletion.
func (c DeletionWorker) validateRawArtifact() error {
	if c.RevisionRoot != "" || c.AnalysisInputRoot != "" || len(c.CoreResultTempRoots) != 0 {
		return fmt.Errorf("raw artifact deletion worker does not use legacy storage roots")
	}

	return c.validateShared()
}

func (c DeletionWorker) validateShared() error {
	if c.StorageID == "" || !filepath.IsAbs(c.CoreRawRoot) || !filepath.IsAbs(c.GoRawRoot) ||
		!filepath.IsAbs(c.CoreWorkspaceRoot) {
		return fmt.Errorf("deletion worker requires existing storage roots and identity")
	}
	if c.ComputeOrigin == "" || (c.ComputeCAFile != "" && !filepath.IsAbs(c.ComputeCAFile)) ||
		len(c.ComputeKey) == 0 || len(c.ComputeKey) > 512 ||
		strings.ContainsFunc(c.ComputeKey, func(r rune) bool { return r < '!' || r > '~' }) {
		return fmt.Errorf("invalid deletion worker Compute configuration")
	}
	if c.PollInterval < time.Millisecond || c.Lease%time.Millisecond != 0 ||
		c.ComputeTimeout <= 0 || c.ComputeTimeout >= c.TickTimeout || c.TickTimeout >= c.Lease {
		return fmt.Errorf("invalid deletion worker timing")
	}

	return nil
}
