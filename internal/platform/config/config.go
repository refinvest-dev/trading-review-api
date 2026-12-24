package config

import (
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	API    = "api"
	Worker = "worker"
)

type Config struct {
	Role              string
	APIMode           string
	OwnerQueryFile    string
	RawRecovery       *RawRecovery
	BookDeletion      *DeletionWorker
	AccountDeletion   *DeletionWorker
	RawArtifactDelete *DeletionWorker
	SessionDeletion   *DeletionWorker
	Normalization     *NormalizationWorker
	Analysis          *AnalysisWorker
	Address           string
	DatabaseURL       string
	LogLevel          slog.Level
	MaxConns          int32
	StartupTimeout    time.Duration
	ProbeTimeout      time.Duration
	CleanupTimeout    time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	DrainTimeout      time.Duration
	ForceJoinTimeout  time.Duration
}

// LogValue intentionally excludes credentials and the complete configuration.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(slog.String("role", c.Role), slog.String("address", c.Address))
}

func Load(role string, lookup func(string) (string, bool)) (Config, error) {
	if lookup == nil {
		return Config{Role: role}, fmt.Errorf("environment lookup required")
	}

	c := Config{
		Role:              role,
		APIMode:           HealthOnly,
		MaxConns:          10,
		StartupTimeout:    5 * time.Second,
		ProbeTimeout:      2 * time.Second,
		CleanupTimeout:    5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		DrainTimeout:      10 * time.Second,
		ForceJoinTimeout:  10 * time.Second,
	}
	if role != API && role != Worker {
		return c, fmt.Errorf("invalid runtime role")
	}

	get := func(key, fallback string) string {
		if value, ok := lookup(key); ok {
			return strings.TrimSpace(value)
		}

		return fallback
	}
	key := "TRADING_REVIEW_API_ADDR"
	fallback := "127.0.0.1:8091"
	if role == Worker {
		key = "TRADING_REVIEW_WORKER_ADDR"
		fallback = "127.0.0.1:8092"
	}

	c.Address = get(key, fallback)
	c.DatabaseURL = get("TRADING_REVIEW_DATABASE_URL", "")
	if role == API {
		c.APIMode = get("TRADING_REVIEW_API_MODE", HealthOnly)
		c.OwnerQueryFile = get("TRADING_REVIEW_OWNER_QUERY_FILE", "")
	} else {
		var err error
		switch get("TRADING_REVIEW_WORKER_MODE", "standby") {
		case "standby":
		case "raw-upload-recovery":
			c.RawRecovery, err = loadRawRecovery(get)
		case "book-deletion":
			c.BookDeletion, err = loadDeletionWorker(get, bookDeletePrefix)
		case "import-session-deletion":
			c.SessionDeletion, err = loadDeletionWorker(get, sessionDeletePrefix)
		case "account-deletion":
			c.AccountDeletion, err = loadDeletionWorker(get, accountDeletePrefix)
		case "raw-artifact-deletion":
			c.RawArtifactDelete, err = loadRawArtifactDeletionWorker(get)
		case "normalization":
			c.Normalization, err = loadNormalizationWorker(get)
		case "analysis":
			c.Analysis, err = loadAnalysisWorker(get)
		default:
			return c, fmt.Errorf("invalid TRADING_REVIEW_WORKER_MODE")
		}
		if err != nil {
			return c, err
		}
	}
	if err := c.LogLevel.UnmarshalText([]byte(get("TRADING_REVIEW_LOG_LEVEL", "INFO"))); err != nil {
		return c, fmt.Errorf("invalid TRADING_REVIEW_LOG_LEVEL")
	}

	max, err := strconv.ParseInt(get("TRADING_REVIEW_DB_MAX_CONNS", "10"), 10, 32)
	if err != nil || max < 1 {
		return c, fmt.Errorf("invalid TRADING_REVIEW_DB_MAX_CONNS")
	}

	c.MaxConns = int32(max)

	for _, item := range []struct {
		key   string
		value *time.Duration
	}{
		{"STARTUP_TIMEOUT", &c.StartupTimeout},
		{"PROBE_TIMEOUT", &c.ProbeTimeout},
		{"TX_CLEANUP_TIMEOUT", &c.CleanupTimeout},
		{"READ_HEADER_TIMEOUT", &c.ReadHeaderTimeout},
		{"WRITE_TIMEOUT", &c.WriteTimeout},
		{"IDLE_TIMEOUT", &c.IdleTimeout},
		{"DRAIN_TIMEOUT", &c.DrainTimeout},
		{"FORCE_JOIN_TIMEOUT", &c.ForceJoinTimeout},
	} {
		key := "TRADING_REVIEW_" + item.key
		if value, ok := lookup(key); ok {
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed <= 0 {
				return c, fmt.Errorf("invalid %s", key)
			}

			*item.value = parsed
		}
	}

	return c, c.Validate()
}

func (c Config) Validate() error {
	if c.Role != API && c.Role != Worker {
		return fmt.Errorf("invalid runtime role")
	}
	if err := c.validateAPIMode(); err != nil {
		return err
	}
	if c.RawRecovery != nil {
		if c.Role != Worker {
			return fmt.Errorf("raw upload recovery requires the Worker role")
		}
		if err := c.RawRecovery.validate(); err != nil {
			return err
		}
	}
	if c.BookDeletion != nil {
		if c.Role != Worker || c.RawRecovery != nil || c.AccountDeletion != nil || c.RawArtifactDelete != nil {
			return fmt.Errorf("book deletion requires a dedicated Worker mode")
		}
		if err := c.BookDeletion.validate(); err != nil {
			return err
		}
	}
	if c.AccountDeletion != nil {
		if c.Role != Worker || c.RawRecovery != nil || c.RawArtifactDelete != nil {
			return fmt.Errorf("account deletion requires a dedicated Worker mode")
		}
		if err := c.AccountDeletion.validate(); err != nil {
			return err
		}
	}
	if c.RawArtifactDelete != nil {
		if c.Role != Worker || c.RawRecovery != nil {
			return fmt.Errorf("raw artifact deletion requires a dedicated Worker mode")
		}
		if err := c.RawArtifactDelete.validateRawArtifact(); err != nil {
			return err
		}
	}
	if c.SessionDeletion != nil {
		if c.Role != Worker || c.RawRecovery != nil || c.BookDeletion != nil || c.AccountDeletion != nil ||
			c.RawArtifactDelete != nil {
			return fmt.Errorf("import session deletion requires a dedicated Worker mode")
		}
		if err := c.SessionDeletion.validate(); err != nil {
			return err
		}
	}
	if c.Normalization != nil {
		if c.Role != Worker || c.RawRecovery != nil || c.BookDeletion != nil || c.AccountDeletion != nil ||
			c.RawArtifactDelete != nil || c.SessionDeletion != nil {
			return fmt.Errorf("normalization requires a dedicated Worker mode")
		}
		if c.MaxConns < minNormalizationConns {
			return fmt.Errorf("normalization requires at least %d database connections", minNormalizationConns)
		}
		if err := c.Normalization.validate(); err != nil {
			return err
		}
	}
	if c.Analysis != nil {
		if c.Role != Worker || c.RawRecovery != nil || c.BookDeletion != nil || c.AccountDeletion != nil ||
			c.RawArtifactDelete != nil || c.SessionDeletion != nil || c.Normalization != nil {
			return fmt.Errorf("analysis requires a dedicated Worker mode")
		}
		if err := c.Analysis.validate(); err != nil {
			return err
		}
		if c.MaxConns < c.Analysis.minConns() {
			return fmt.Errorf("analysis requires at least %d database connections", c.Analysis.minConns())
		}
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("missing TRADING_REVIEW_DATABASE_URL")
	}

	_, port, addressErr := net.SplitHostPort(c.Address)
	_, portErr := strconv.ParseUint(port, 10, 16)
	if addressErr != nil || portErr != nil {
		return fmt.Errorf("invalid runtime listen address")
	}

	if c.MaxConns < 1 {
		return fmt.Errorf("invalid database pool limit")
	}

	for _, duration := range []time.Duration{
		c.StartupTimeout,
		c.ProbeTimeout,
		c.CleanupTimeout,
		c.ReadHeaderTimeout,
		c.WriteTimeout,
		c.IdleTimeout,
		c.DrainTimeout,
		c.ForceJoinTimeout,
	} {
		if duration <= 0 {
			return fmt.Errorf("runtime timeout must be positive")
		}
	}

	return nil
}
