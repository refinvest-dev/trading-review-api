package txscope

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
)

func TestCommitResponseLossRecoversByDurableKey(t *testing.T) {
	db := testdb.Open(t)
	runner := New(db.Pool)
	lost := errors.New("simulated response loss after real commit")
	runner.commit = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		return lost
	}
	err := runner.Run(context.Background(), func(ctx context.Context, s *Scope) error {
		if _, err := s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES ('commit-loss')"); err != nil {
			return err
		}
		_, err := s.Exec(ctx, db.Pool, "INSERT INTO records(key,txid) VALUES ('commit-loss',txid_current())")
		return err
	})
	if !errors.Is(err, ErrCommitUnknown) || !errors.Is(err, lost) {
		t.Fatalf("ambiguous outcome not preserved: %v", err)
	}
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM records WHERE key='commit-loss'").Scan(&n); err != nil || n != 1 {
		t.Fatal("durable lookup did not recover committed result")
	}
}

func TestServerRollbackIsNotUnknown(t *testing.T) {
	db := testdb.Open(t)
	runner := New(db.Pool)
	err := runner.Run(context.Background(), func(ctx context.Context, s *Scope) error {
		if _, err := s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES ('duplicate')"); err != nil {
			return err
		}
		// Deliberately ignore a SQL failure to exercise COMMIT -> rollback classification.
		_, _ = s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES ('duplicate')")
		return nil
	})
	if !errors.Is(err, pgx.ErrTxCommitRollback) || errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("explicit rollback misclassified: %v", err)
	}
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM operations WHERE key='duplicate'").Scan(&n); err != nil || n != 0 {
		t.Fatal("aborted transaction persisted a row")
	}
}

func TestDeferredConstraintFailureIsNotUnknown(t *testing.T) {
	db := testdb.Open(t)
	err := New(db.Pool).Run(context.Background(), func(ctx context.Context, s *Scope) error {
		_, err := s.Exec(ctx, db.Pool, "INSERT INTO deferred_checks(key,parent) VALUES ('deferred','missing')")
		return err
	})
	var server *pgconn.PgError
	if !errors.As(err, &server) || server.Code != "23503" || errors.Is(err, ErrCommitUnknown) {
		t.Fatalf("deferred constraint misclassified: %v", err)
	}
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM deferred_checks").Scan(&n); err != nil || n != 0 {
		t.Fatal("rejected commit persisted a row")
	}
}

func TestMissingScopeDoesNotNeedDatabase(t *testing.T) {
	var s *Scope
	if _, err := s.Exec(context.Background(), nil, "SELECT 1"); !errors.Is(err, ErrNoTx) {
		t.Fatal("missing scope must fail before I/O")
	}
	if _, err := new(Scope).Exec(context.Background(), nil, "SELECT 1"); !errors.Is(err, ErrClosed) {
		t.Fatal("zero scope must fail before I/O")
	}
}

// Classification seam: this does not claim PostgreSQL emitted 40003 naturally.
func TestStatementCompletionUnknownCannotProveRollback(t *testing.T) {
	db := testdb.Open(t)
	runner := New(db.Pool)
	runner.commit = func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		return &pgconn.PgError{Code: "40003", Message: "controlled classification fixture"}
	}
	err := runner.Run(context.Background(), func(ctx context.Context, s *Scope) error {
		_, err := s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES('statement-unknown')")
		return err
	})
	var server *pgconn.PgError
	if !errors.Is(err, ErrCommitUnknown) || !errors.As(err, &server) || server.Code != "40003" {
		t.Fatalf("SQLSTATE 40003 misclassified: %v", err)
	}
	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM operations WHERE key='statement-unknown'").Scan(&n); err != nil || n != 1 {
		t.Fatal("durable committed outcome not recovered")
	}
}
