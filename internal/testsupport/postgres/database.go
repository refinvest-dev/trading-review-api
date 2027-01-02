// Package postgres owns only unique disposable schemas in refinvest_integration.
package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Database struct {
	Pool  *pgxpool.Pool
	Other *pgxpool.Pool
}

// InstallMigration applies one file of the repository's migrations directory, such as
// "tradingrecord/0013_import_pin_origins.sql", to the schema of a disposable fixture.
func InstallMigration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) {
	t.Helper()

	// A test runs in the directory of its package, at any depth below the module root.
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatal("module root not found")
		}
		root = parent
	}

	ddl, err := os.ReadFile(filepath.Join(root, "migrations", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		t.Fatalf("migration %s failed: %v", name, err)
	}
}

func Open(t *testing.T) Database {
	t.Helper()
	dsn := os.Getenv("TRADING_REVIEW_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("TRADING_REVIEW_REQUIRE_DB") == "1" {
			t.Fatal("integration DB required")
		}

		t.Skip("set TRADING_REVIEW_TEST_DATABASE_URL to run PostgreSQL experiments")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid integration DB configuration (details suppressed)")
	}

	if cfg.ConnConfig.Database != "refinvest_integration" {
		t.Fatal("refusing non-integration database")
	}

	if h := cfg.ConnConfig.Host; h != "localhost" && h != "127.0.0.1" && h != "::1" {
		t.Fatal("only loopback integration DB is allowed")
	}

	for _, fallback := range cfg.ConnConfig.Fallbacks {
		if h := fallback.Host; h != "localhost" && h != "127.0.0.1" && h != "::1" {
			t.Fatal("remote fallback is not allowed")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	admin, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal("integration DB pool setup failed")
	}

	var name string
	if err := admin.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil ||
		name != "refinvest_integration" {
		admin.Close()
		t.Fatal("integration DB identity verification failed")
	}

	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		admin.Close()
		t.Fatal(err)
	}

	schema := "tr_tx_" + hex.EncodeToString(random[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal("fixture schema creation failed")
	}
	// Register cleanup immediately, including if table/pool setup fails.
	t.Cleanup(func() {
		defer admin.Close()

		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()

		if !strings.HasPrefix(schema, "tr_tx_") || len(schema) != 30 {
			t.Error("invalid owned schema name")
			return
		}

		var current string
		if err := admin.QueryRow(cleanup, "SELECT current_database()").Scan(&current); err != nil ||
			current != "refinvest_integration" {
			t.Error("cleanup database identity check failed")
			return
		}

		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error("owned fixture schema cleanup failed")
		}
	})
	_, err = admin.Exec(ctx, "CREATE TABLE "+quoted+`.operations(key text PRIMARY KEY);
CREATE TABLE `+quoted+`.records(key text PRIMARY KEY REFERENCES `+quoted+`.operations(key), txid bigint NOT NULL);
CREATE TABLE `+quoted+`.analyses(key text PRIMARY KEY REFERENCES `+quoted+`.records(key), txid bigint NOT NULL);
CREATE TABLE `+quoted+`.ack_outbox(key text PRIMARY KEY REFERENCES `+quoted+`.analyses(key));
CREATE TABLE `+quoted+`.deferred_checks(key text PRIMARY KEY, parent text REFERENCES `+quoted+`.operations(key) DEFERRABLE INITIALLY DEFERRED);`)
	if err != nil {
		t.Fatal("fixture table creation failed")
	}

	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = make(map[string]string)
	}

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal("fixture pool creation failed")
	}

	t.Cleanup(pool.Close)
	other, err := pgxpool.NewWithConfig(ctx, cfg.Copy())
	if err != nil {
		t.Fatal("second fixture pool creation failed")
	}

	t.Cleanup(other.Close)
	return Database{Pool: pool, Other: other}
}
