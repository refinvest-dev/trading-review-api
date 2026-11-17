package txscope_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

func TestServerRollbackIsNotUnknown(t *testing.T) {
	db := testdb.Open(t)
	runner := txscope.New(db.Pool)
	err := runner.Run(context.Background(), func(ctx context.Context, s *txscope.Scope) error {
		if _, err := s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES ('duplicate')"); err != nil {
			return err
		}
		// Deliberately ignore a SQL failure to exercise COMMIT -> rollback classification.
		_, _ = s.Exec(ctx, db.Pool, "INSERT INTO operations(key) VALUES ('duplicate')")
		return nil
	})
	if !errors.Is(err, pgx.ErrTxCommitRollback) || errors.Is(err, txscope.ErrCommitUnknown) {
		t.Fatalf("explicit rollback misclassified: %v", err)
	}

	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM operations WHERE key='duplicate'").Scan(&n); err != nil ||
		n != 0 {
		t.Fatal("aborted transaction persisted a row")
	}
}

func TestDeferredConstraintFailureIsNotUnknown(t *testing.T) {
	db := testdb.Open(t)
	err := txscope.New(db.Pool).Run(context.Background(), func(ctx context.Context, s *txscope.Scope) error {
		_, err := s.Exec(ctx, db.Pool, "INSERT INTO deferred_checks(key,parent) VALUES ('deferred','missing')")
		return err
	})
	var server *pgconn.PgError
	if !errors.As(err, &server) || server.Code != "23503" || errors.Is(err, txscope.ErrCommitUnknown) {
		t.Fatalf("deferred constraint misclassified: %v", err)
	}

	var n int
	if err := db.Pool.QueryRow(context.Background(), "SELECT count(*) FROM deferred_checks").Scan(&n); err != nil ||
		n != 0 {
		t.Fatal("rejected commit persisted a row")
	}
}

func TestMissingScopeDoesNotNeedDatabase(t *testing.T) {
	var s *txscope.Scope
	if _, err := s.Exec(context.Background(), nil, "SELECT 1"); !errors.Is(err, txscope.ErrNoTx) {
		t.Fatal("missing scope must fail before I/O")
	}

	if _, err := new(txscope.Scope).Exec(context.Background(), nil, "SELECT 1"); !errors.Is(err, txscope.ErrClosed) {
		t.Fatal("zero scope must fail before I/O")
	}
}
