package dbretry_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/dbretry"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

func fixture(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.Open(t)
	_, err := db.Pool.Exec(context.Background(), `CREATE TABLE retry_locks(id int PRIMARY KEY);
INSERT INTO retry_locks VALUES(1),(2);
CREATE TABLE retry_counter(n int NOT NULL);INSERT INTO retry_counter VALUES(0);
CREATE TABLE retry_events(id text PRIMARY KEY,txid bigint NOT NULL);`)
	if err != nil {
		t.Fatal(err)
	}

	return db.Pool
}

type result struct {
	name  string
	calls int
	ids   []int64
	err   error
}

func concurrent(t *testing.T, serializable bool) {
	t.Helper()
	pool := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan result, 2)
	joined := make(chan struct{})
	var observed atomic.Int32

	for worker := 0; worker < 2; worker++ {
		go func(worker int) {
			out := result{name: fmt.Sprint(worker)}
			out.err = dbretry.Run(ctx, 2, txscope.New(pool).Run, func(ctx context.Context, s *txscope.Scope) error {
				out.calls++
				if serializable {
					if _, err := s.Exec(ctx, pool, "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE"); err != nil {
						return err
					}
				}

				var id int64
				if err := s.Scan(ctx, pool, "SELECT txid_current()", nil, &id); err != nil {
					return err
				}

				out.ids = append(out.ids, id)
				var value int
				if serializable {
					if err := s.Scan(ctx, pool, "SELECT n FROM retry_counter", nil, &value); err != nil {
						return err
					}
				} else {
					if _, err := s.Exec(ctx, pool, "SELECT id FROM retry_locks WHERE id=$1 FOR UPDATE", worker+1); err != nil {
						return err
					}
				}

				if _, err := s.Exec(ctx, pool, "INSERT INTO retry_events(id,txid) VALUES($1,$2)", out.name, id); err != nil {
					return err
				}

				if out.calls == 1 {
					ready <- struct{}{}

					select {
					case <-release:
					case <-ctx.Done():
						return ctx.Err()
					}
				}

				var err error
				if serializable {
					_, err = s.Exec(ctx, pool, "UPDATE retry_counter SET n=$1", value+1)
				} else {
					_, err = s.Exec(ctx, pool, "SELECT id FROM retry_locks WHERE id=$1 FOR UPDATE", 2-worker)
					if err == nil {
						_, err = s.Exec(ctx, pool, "UPDATE retry_counter SET n=n+1")
					}
				}

				if err != nil {
					var server *pgconn.PgError
					expected := "40P01"
					if serializable {
						expected = "40001"
					}

					if errors.As(err, &server) && server.Code == expected {
						observed.Add(1)
					}
				}

				return err
			})
			done <- out
		}(worker)
	}
	// Join is independent of whether assertions below succeed.
	results := make(chan []result, 1)
	go func() {
		defer close(joined)

		results <- []result{<-done, <-done}
	}()
	t.Cleanup(func() {
		cancel()

		select {
		case <-joined:
		case <-time.After(6 * time.Second):
			t.Error("retry workers did not join")
		}
	})

	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case <-joined:
			t.Fatal("worker failed before collision barrier")
		case <-ctx.Done():
			t.Fatal("collision barrier timed out")
		}
	}

	close(release)
	var completed []result

	select {
	case completed = <-results:
	case <-ctx.Done():
		t.Fatal("DB retry timed out")
	}

	if observed.Load() != 1 {
		t.Fatalf("expected one real server conflict, got %d", observed.Load())
	}

	total := 0

	for _, out := range completed {
		if out.err != nil {
			t.Fatal(out.err)
		}

		total += out.calls
		if len(out.ids) != out.calls || (len(out.ids) == 2 && out.ids[0] == out.ids[1]) {
			t.Fatal("retry reused transaction identity")
		}

		var stored int64
		if err := pool.QueryRow(context.Background(), "SELECT txid FROM retry_events WHERE id=$1", out.name).Scan(&stored); err != nil {
			t.Fatal(err)
		}

		if stored != out.ids[len(out.ids)-1] {
			t.Fatal("failed attempt event survived")
		}
	}

	if total != 3 {
		t.Fatalf("expected exactly one replay, got %d calls", total)
	}

	var n, events int
	if err := pool.QueryRow(context.Background(), "SELECT n,(SELECT count(*) FROM retry_events) FROM retry_counter").Scan(&n, &events); err != nil {
		t.Fatal(err)
	}

	if n != 2 || events != 2 {
		t.Fatal("DB unit replay lost update or duplicated effects")
	}
}

func TestRealDeadlockRetriesWholeUnitInFreshTransaction(t *testing.T) { concurrent(t, false) }

func TestRealSerializationFailureRereadsStateInFreshTransaction(t *testing.T) { concurrent(t, true) }

const abortSQL = `DO $$ BEGIN RAISE EXCEPTION 'controlled fixture abort' USING ERRCODE='40001'; END $$`

func TestServerAbortStopsAtAttemptBudgetAndRollsBackEachAttempt(t *testing.T) {
	pool := fixture(t)
	calls := 0
	var ids []int64
	err := dbretry.Run(context.Background(), 2, txscope.New(pool).Run, func(ctx context.Context, s *txscope.Scope) error {
		calls++
		var id int64
		if err := s.Scan(ctx, pool, "SELECT txid_current()", nil, &id); err != nil {
			return err
		}

		ids = append(ids, id)
		if _, err := s.Exec(ctx, pool, "INSERT INTO retry_events(id,txid) VALUES('budget',$1)", id); err != nil {
			return err
		}

		_, err := s.Exec(ctx, pool, abortSQL)
		return err
	})
	var server *pgconn.PgError
	if calls != 2 ||
		!errors.Is(err, dbretry.ErrBudget) ||
		!errors.As(err, &server) ||
		server.Code != "40001" ||
		dbretry.Retryable(err) ||
		ids[0] == ids[1] {
		t.Fatalf("attempt budget not enforced: %v", err)
	}

	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM retry_events").Scan(&n); err != nil ||
		n != 0 {
		t.Fatal("exhausted retry left effects")
	}
}

func TestCancellationBetweenAttemptsStopsReplay(t *testing.T) {
	pool := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	err := dbretry.Run(ctx, 2, txscope.New(pool).Run, func(ctx context.Context, s *txscope.Scope) error {
		calls++
		_, err := s.Exec(ctx, pool, abortSQL)
		cancel()
		return err
	})
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled retry continued: %v", err)
	}
}

func TestUnknownCleanupCancellationAndBudgetOverrideSQLRetryCode(t *testing.T) {
	serial := &pgconn.PgError{Code: "40001"}

	for _, cause := range []error{
		txscope.ErrCommitUnknown,
		txscope.ErrRollbackCleanup,
		context.Canceled,
		context.DeadlineExceeded,
		dbretry.ErrBudget,
	} {
		if dbretry.Retryable(errors.Join(cause, serial)) {
			t.Errorf("unsafe error tree retried: %v", cause)
		}
	}

	for _, code := range []string{"23505", "23P01", "42601", "57014", "40003"} {
		if dbretry.Retryable(&pgconn.PgError{Code: code}) {
			t.Errorf("unapproved SQLSTATE retried: %s", code)
		}
	}
}

func TestInvalidBudgetDoesNotEnterTransaction(t *testing.T) {
	calls := 0
	err := dbretry.Run(
		context.Background(),
		0,
		func(context.Context, func(context.Context, *txscope.Scope) error) error {
			calls++
			return nil
		},
		nil,
	)
	if !errors.Is(err, dbretry.ErrBudget) || calls != 0 {
		t.Fatal("invalid budget started a transaction")
	}
}
