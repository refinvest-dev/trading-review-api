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
)

type DeletionWorker struct {
	CoreRawRoot, GoRawRoot, StorageID string
	CoreWorkspaceRoot, RevisionRoot   string
	CoreResultTempRoots               []string
	ComputeOrigin, ComputeCAFile      string
	ComputeKey                        string
	PollInterval, TickTimeout, Lease  time.Duration
	ComputeTimeout                    time.Duration
}

func loadDeletionWorker(get func(key, fallback string) string, prefix string) (*DeletionWorker, error) {
	c := &DeletionWorker{
		CoreRawRoot:       get(prefix+"CORE_RAW_ROOT", ""),
		GoRawRoot:         get(prefix+"GO_RAW_ROOT", ""),
		StorageID:         get(prefix+"STORAGE_ID", ""),
		CoreWorkspaceRoot: get(prefix+"CORE_WORKSPACE_ROOT", ""),
		RevisionRoot:      get(prefix+"REVISION_ROOT", ""),
		ComputeOrigin:     get(prefix+"COMPUTE_ORIGIN", ""),
		ComputeCAFile:     get(prefix+"COMPUTE_CA_FILE", ""),
		ComputeKey:        get("REFINVEST_INTERNAL_API_KEY", ""),
	}
	for _, path := range strings.Split(get(prefix+"CORE_TEMP_ROOTS", ""), ",") {
		c.CoreResultTempRoots = append(c.CoreResultTempRoots, strings.TrimSpace(path))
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

	return c, c.validate()
}

func (c DeletionWorker) validate() error {
	if c.StorageID == "" || len(c.CoreResultTempRoots) == 0 ||
		!filepath.IsAbs(c.CoreRawRoot) || !filepath.IsAbs(c.GoRawRoot) ||
		!filepath.IsAbs(c.CoreWorkspaceRoot) || !filepath.IsAbs(c.RevisionRoot) {
		return fmt.Errorf("deletion worker requires existing storage roots and identity")
	}
	for _, root := range c.CoreResultTempRoots {
		if !filepath.IsAbs(root) {
			return fmt.Errorf("deletion worker requires absolute Core temp roots")
		}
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
