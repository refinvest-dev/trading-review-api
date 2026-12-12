package config

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type BookDeletion struct {
	CoreRawRoot, GoRawRoot, StorageID string
	CoreWorkspaceRoot, RevisionRoot   string
	CoreResultTempRoots               []string
	ComputeOrigin, ComputeCAFile      string
	ComputeKey                        string
	PollInterval, TickTimeout, Lease  time.Duration
	ComputeTimeout                    time.Duration
}

func loadBookDeletion(get func(key, fallback string) string) (*BookDeletion, error) {
	c := &BookDeletion{
		CoreRawRoot:       get("TRADING_REVIEW_BOOK_DELETE_CORE_RAW_ROOT", ""),
		GoRawRoot:         get("TRADING_REVIEW_BOOK_DELETE_GO_RAW_ROOT", ""),
		StorageID:         get("TRADING_REVIEW_BOOK_DELETE_STORAGE_ID", ""),
		CoreWorkspaceRoot: get("TRADING_REVIEW_BOOK_DELETE_CORE_WORKSPACE_ROOT", ""),
		RevisionRoot:      get("TRADING_REVIEW_BOOK_DELETE_REVISION_ROOT", ""),
		ComputeOrigin:     get("TRADING_REVIEW_BOOK_DELETE_COMPUTE_ORIGIN", ""),
		ComputeCAFile:     get("TRADING_REVIEW_BOOK_DELETE_COMPUTE_CA_FILE", ""),
		ComputeKey:        get("REFINVEST_INTERNAL_API_KEY", ""),
	}
	for _, path := range strings.Split(get("TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS", ""), ",") {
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
		key := "TRADING_REVIEW_BOOK_DELETE_" + item.name
		parsed, err := time.ParseDuration(get(key, item.fallback))
		if err != nil {
			return nil, fmt.Errorf("invalid %s", key)
		}
		*item.value = parsed
	}

	return c, c.validate()
}

func (c BookDeletion) validate() error {
	if c.StorageID == "" || len(c.CoreResultTempRoots) == 0 ||
		!filepath.IsAbs(c.CoreRawRoot) || !filepath.IsAbs(c.GoRawRoot) ||
		!filepath.IsAbs(c.CoreWorkspaceRoot) || !filepath.IsAbs(c.RevisionRoot) {
		return fmt.Errorf("book deletion requires existing storage roots and identity")
	}
	for _, root := range c.CoreResultTempRoots {
		if !filepath.IsAbs(root) {
			return fmt.Errorf("book deletion requires absolute Core temp roots")
		}
	}
	if c.ComputeOrigin == "" || (c.ComputeCAFile != "" && !filepath.IsAbs(c.ComputeCAFile)) ||
		len(c.ComputeKey) == 0 || len(c.ComputeKey) > 512 ||
		strings.ContainsFunc(c.ComputeKey, func(r rune) bool { return r < '!' || r > '~' }) {
		return fmt.Errorf("invalid book deletion Compute configuration")
	}
	if c.PollInterval < time.Millisecond || c.Lease%time.Millisecond != 0 ||
		c.ComputeTimeout <= 0 || c.ComputeTimeout >= c.TickTimeout || c.TickTimeout >= c.Lease {
		return fmt.Errorf("invalid book deletion worker timing")
	}

	return nil
}
