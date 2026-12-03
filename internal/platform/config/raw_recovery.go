package config

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"
)

type RawRecovery struct {
	Root, StorageID        string
	Interval, BatchTimeout time.Duration
	BatchSize              int
}

func loadRawRecovery(get func(key, fallback string) string) (*RawRecovery, error) {
	switch get("TRADING_REVIEW_WORKER_MODE", "standby") {
	case "standby":
		return nil, nil
	case "raw-upload-recovery":
	default:
		return nil, fmt.Errorf("invalid TRADING_REVIEW_WORKER_MODE")
	}

	c := &RawRecovery{
		Root:      get("TRADING_REVIEW_RAW_RECOVERY_ROOT", ""),
		StorageID: get("TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID", ""),
	}
	var err error
	c.Interval, err = time.ParseDuration(get("TRADING_REVIEW_RAW_RECOVERY_INTERVAL", "1m"))
	if err != nil {
		return nil, fmt.Errorf("invalid TRADING_REVIEW_RAW_RECOVERY_INTERVAL")
	}
	c.BatchTimeout, err = time.ParseDuration(get("TRADING_REVIEW_RAW_RECOVERY_BATCH_TIMEOUT", "10s"))
	if err != nil {
		return nil, fmt.Errorf("invalid TRADING_REVIEW_RAW_RECOVERY_BATCH_TIMEOUT")
	}
	batch, err := strconv.ParseInt(get("TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE", "20"), 10, 32)
	if err != nil {
		return nil, fmt.Errorf("invalid TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE")
	}
	c.BatchSize = int(batch)
	return c, c.validate()
}

func (c RawRecovery) validate() error {
	if !filepath.IsAbs(c.Root) || c.StorageID == "" {
		return fmt.Errorf("raw upload recovery requires an existing storage root and identity")
	}
	if c.Interval <= 0 || c.BatchTimeout <= 0 || c.BatchSize <= 0 {
		return fmt.Errorf("invalid raw upload recovery batch settings")
	}
	return nil
}
