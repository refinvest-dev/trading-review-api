package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBookDeletionWorkerRequiresExplicitModeAndPreparedSettings(t *testing.T) {
	root := t.TempDir()
	values := map[string]string{
		"TRADING_REVIEW_DATABASE_URL":                    "fixture",
		"TRADING_REVIEW_BOOK_DELETE_CORE_RAW_ROOT":       root,
		"TRADING_REVIEW_BOOK_DELETE_GO_RAW_ROOT":         root,
		"TRADING_REVIEW_BOOK_DELETE_STORAGE_ID":          "00000000-0000-4000-8000-000000000010",
		"TRADING_REVIEW_BOOK_DELETE_CORE_WORKSPACE_ROOT": root,
		"TRADING_REVIEW_BOOK_DELETE_REVISION_ROOT":       root,
		"TRADING_REVIEW_BOOK_DELETE_CORE_TEMP_ROOTS":     root,
		"TRADING_REVIEW_BOOK_DELETE_COMPUTE_ORIGIN":      "https://example.test",
		"REFINVEST_INTERNAL_API_KEY":                     "fixture-key",
	}
	lookup := func(key string) (string, bool) {
		value, present := values[key]
		return value, present
	}
	if cfg, err := Load(Worker, lookup); err != nil || cfg.BookDeletion != nil {
		t.Fatalf("standby selected book deletion: %v", err)
	}

	values["TRADING_REVIEW_WORKER_MODE"] = "book-deletion"
	settings, err := ReadSettings(filepath.Join(root, ".env"), lookup)
	if err != nil {
		t.Fatal(err)
	}
	values["TRADING_REVIEW_BOOK_DELETE_TICK_TIMEOUT"] = "1m"
	cfg, err := settings.Runtime(Worker)
	if err != nil || cfg.BookDeletion == nil || cfg.RawRecovery != nil ||
		cfg.BookDeletion.PollInterval != time.Second || cfg.BookDeletion.ComputeTimeout != 5*time.Second ||
		cfg.BookDeletion.TickTimeout != 20*time.Second || cfg.BookDeletion.Lease != time.Minute {
		t.Fatalf("invalid snapshot of the book deletion mode: %v", err)
	}
	if _, err := Load(Worker, lookup); err == nil {
		t.Fatal("tick was allowed to exhaust its lease budget")
	}
	values["TRADING_REVIEW_BOOK_DELETE_TICK_TIMEOUT"] = "20s"
	values["REFINVEST_INTERNAL_API_KEY"] = ""
	if _, err := Load(Worker, lookup); err == nil {
		t.Fatal("missing Compute credential was allowed")
	}
	if cfg, err := Load(API, lookup); err != nil || cfg.BookDeletion != nil {
		t.Fatalf("book deletion Worker mode affected the API: %v", err)
	}
}

func TestAccountDeletionWorkerLoadsOnlyItsSettings(t *testing.T) {
	root := t.TempDir()
	values := map[string]string{
		"TRADING_REVIEW_DATABASE_URL": "fixture",
		"TRADING_REVIEW_WORKER_MODE":  "account-deletion",
		"REFINVEST_INTERNAL_API_KEY":  "fixture-key",
	}
	for _, key := range []string{"CORE_RAW_ROOT", "GO_RAW_ROOT", "CORE_WORKSPACE_ROOT", "REVISION_ROOT", "CORE_TEMP_ROOTS"} {
		values[accountDeletePrefix+key] = root
	}
	values[accountDeletePrefix+"STORAGE_ID"] = "00000000-0000-4000-8000-000000000010"
	values[accountDeletePrefix+"COMPUTE_ORIGIN"] = "https://example.test"
	values[accountDeletePrefix+"POLL_INTERVAL"] = "250ms"
	values[bookDeletePrefix+"TICK_TIMEOUT"] = "invalid"
	lookup := func(key string) (string, bool) {
		value, present := values[key]
		return value, present
	}
	settings, err := ReadSettings(filepath.Join(root, ".env"), lookup)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := settings.Runtime(Worker)
	if err != nil || cfg.AccountDeletion == nil || cfg.BookDeletion != nil || cfg.RawRecovery != nil ||
		cfg.AccountDeletion.PollInterval != 250*time.Millisecond {
		t.Fatalf("invalid Account deletion settings: %v", err)
	}
	if cfg, err := settings.Runtime(API); err != nil || cfg.AccountDeletion != nil {
		t.Fatalf("Account deletion Worker mode affected the API: %v", err)
	}
	cfg.BookDeletion = cfg.AccountDeletion
	if err := cfg.Validate(); err == nil {
		t.Fatal("multiple Worker modes were accepted")
	}
}
