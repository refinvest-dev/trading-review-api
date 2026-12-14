package config

import "log/slog"

// Settings holds one private snapshot of supported startup inputs. Its typed
// accessors do not reopen .env or consult a changing process lookup.
type Settings struct {
	values map[string]string
}

// ReadSettings reads one optional dotenv file and captures explicitly present
// process values (including empty ones) above it. It never mutates the process.
func ReadSettings(path string, lookup func(string) (string, bool)) (Settings, error) {
	lookup, err := dotEnvLookup(path, lookup)
	if err != nil {
		return Settings{}, err
	}

	settings := Settings{values: make(map[string]string)}
	for _, key := range []string{
		"TRADING_REVIEW_DATABASE_URL",
		"TRADING_REVIEW_API_MODE",
		"TRADING_REVIEW_OWNER_QUERY_FILE",
		"TRADING_REVIEW_API_ADDR",
		"TRADING_REVIEW_WORKER_ADDR",
		"TRADING_REVIEW_WORKER_MODE",
		"TRADING_REVIEW_RAW_RECOVERY_ROOT",
		"TRADING_REVIEW_RAW_RECOVERY_STORAGE_ID",
		"TRADING_REVIEW_RAW_RECOVERY_INTERVAL",
		"TRADING_REVIEW_RAW_RECOVERY_BATCH_TIMEOUT",
		"TRADING_REVIEW_RAW_RECOVERY_BATCH_SIZE",
		"TRADING_REVIEW_BOOK_DELETE_CORE_RAW_ROOT",
		"TRADING_REVIEW_BOOK_DELETE_GO_RAW_ROOT",
		"TRADING_REVIEW_BOOK_DELETE_STORAGE_ID",
		"TRADING_REVIEW_BOOK_DELETE_CORE_WORKSPACE_ROOT",
		"TRADING_REVIEW_BOOK_DELETE_REVISION_ROOT",
		"TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS",
		"TRADING_REVIEW_BOOK_DELETE_COMPUTE_ORIGIN",
		"TRADING_REVIEW_BOOK_DELETE_COMPUTE_CA_FILE",
		"TRADING_REVIEW_BOOK_DELETE_POLL_INTERVAL",
		"TRADING_REVIEW_BOOK_DELETE_TICK_TIMEOUT",
		"TRADING_REVIEW_BOOK_DELETE_LEASE",
		"TRADING_REVIEW_BOOK_DELETE_COMPUTE_TIMEOUT",
		"TRADING_REVIEW_ACCOUNT_DELETE_CORE_RAW_ROOT",
		"TRADING_REVIEW_ACCOUNT_DELETE_GO_RAW_ROOT",
		"TRADING_REVIEW_ACCOUNT_DELETE_STORAGE_ID",
		"TRADING_REVIEW_ACCOUNT_DELETE_CORE_WORKSPACE_ROOT",
		"TRADING_REVIEW_ACCOUNT_DELETE_REVISION_ROOT",
		"TRADING_REVIEW_ACCOUNT_DELETE_CORE_TEMP_ROOTS",
		"TRADING_REVIEW_ACCOUNT_DELETE_COMPUTE_ORIGIN",
		"TRADING_REVIEW_ACCOUNT_DELETE_COMPUTE_CA_FILE",
		"TRADING_REVIEW_ACCOUNT_DELETE_POLL_INTERVAL",
		"TRADING_REVIEW_ACCOUNT_DELETE_TICK_TIMEOUT",
		"TRADING_REVIEW_ACCOUNT_DELETE_LEASE",
		"TRADING_REVIEW_ACCOUNT_DELETE_COMPUTE_TIMEOUT",
		"REFINVEST_INTERNAL_API_KEY",
		"TRADING_REVIEW_LOG_LEVEL",
		"TRADING_REVIEW_DB_MAX_CONNS",
		"TRADING_REVIEW_STARTUP_TIMEOUT",
		"TRADING_REVIEW_PROBE_TIMEOUT",
		"TRADING_REVIEW_TX_CLEANUP_TIMEOUT",
		"TRADING_REVIEW_READ_HEADER_TIMEOUT",
		"TRADING_REVIEW_WRITE_TIMEOUT",
		"TRADING_REVIEW_IDLE_TIMEOUT",
		"TRADING_REVIEW_DRAIN_TIMEOUT",
		"TRADING_REVIEW_FORCE_JOIN_TIMEOUT",
		"TRADING_REVIEW_IMPORT_PIN_DIRECTORY",
		"TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE",
		"TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256",
		"TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT",
	} {
		if value, present := lookup(key); present {
			settings.values[key] = value
		}
	}

	return settings, nil
}

func (s Settings) Runtime(role string) (Config, error) {
	return Load(role, s.lookup)
}

func (s Settings) ImportPins() (ImportPins, error) {
	return LoadImportPins(s.lookup)
}

func (s Settings) LogValue() slog.Value {
	return slog.StringValue("startup_settings")
}

func (s Settings) lookup(key string) (string, bool) {
	value, present := s.values[key]
	return value, present
}
