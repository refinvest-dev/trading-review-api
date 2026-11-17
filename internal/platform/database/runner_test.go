package database

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

func TestRunnerRequiresValidCleanupAndExplicitObservation(t *testing.T) {
	db := postgres.Open(t)

	for _, options := range []Options{
		{},
		{CleanupTimeout: time.Second},
		{ObserveCleanup: func(error) {}},
		{
			CleanupTimeout: time.Second,
			ObserveCleanup: func(error) {},
			Isolation:      "unsupported",
		},
	} {
		if _, err := NewRunner(db.Pool, options); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("invalid configuration accepted: %v", err)
		}
	}

	if _, err := NewRunner(nil, Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("nil pool accepted")
	}
}

func TestRunnerOverridesSessionIsolationDefault(t *testing.T) {
	db := postgres.Open(t)
	// This changes only the fixture connection's session default, never DB settings.
	conn, err := db.Pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if _, err = conn.Exec(context.Background(), "SET default_transaction_isolation='serializable'"); err != nil {
		t.Fatal(err)
	}

	conn.Release()
	runner, err := NewRunner(db.Pool, Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}

	err = runner.Run(context.Background(), func(ctx context.Context, s *Scope) error {
		var isolation string
		if err := s.Scan(ctx, db.Pool, "SHOW transaction_isolation", nil, &isolation); err != nil {
			return err
		}

		if isolation != "read committed" {
			t.Errorf("wrong default isolation: %s", isolation)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err = Readiness(context.Background(), db.Pool, runner); err != nil {
		t.Fatal(err)
	}
}

func TestCommitOutcomeClassificationIsConservative(t *testing.T) {
	for _, tc := range []struct {
		err     error
		unknown bool
	}{
		{pgx.ErrTxCommitRollback, false},
		{&pgconn.PgError{Code: "23503"}, false},
		{&pgconn.PgError{Code: "40001"}, false},
		{&pgconn.PgError{Code: "40P01"}, false},
		{&pgconn.PgError{Code: "40003"}, true},
		{io.ErrUnexpectedEOF, true},
		{context.Canceled, true},
	} {
		result := commitFailure(tc.err)
		if errors.Is(result, ErrCommitUnknown) != tc.unknown || !errors.Is(result, tc.err) {
			t.Fatalf("classification lost outcome/cause: %v", result)
		}
	}
}

func TestReadinessRejectsReadOnlyDatabaseSession(t *testing.T) {
	db := postgres.Open(t)
	conn, err := db.Pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if _, err = conn.Exec(context.Background(), "SET default_transaction_read_only=on"); err != nil {
		t.Fatal(err)
	}

	conn.Release()
	runner, err := NewRunner(db.Pool, Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}

	if err = Readiness(context.Background(), db.Pool, runner); !errors.Is(err, ErrNotReady) {
		t.Fatalf("read-only database reported ready: %v", err)
	}
}

func TestPoolConfigurationErrorDoesNotExposeURL(t *testing.T) {
	const secret = "private-password-marker"
	_, err := Open(context.Background(), "postgres://name:"+secret+"@[invalid", "api", 2)
	if !errors.Is(err, ErrConnectionConfig) || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe configuration error: %v", err)
	}
}
