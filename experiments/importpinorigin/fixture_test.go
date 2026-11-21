package importpinorigin_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

type harness struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	other  *pgxpool.Pool
	runner *database.Runner
}

func setup(t *testing.T) *harness {
	t.Helper()
	db := postgres.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	if _, err := db.Pool.Exec(ctx, fixtureDDL); err != nil {
		t.Fatal(err)
	}
	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("fixture cleanup failed; details suppressed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	var version string
	if err := db.Pool.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("PostgreSQL %s; READ COMMITTED; owned disposable integration schema", version)
	return &harness{ctx: ctx, pool: db.Pool, other: db.Other, runner: runner}
}

func (h *harness) run(fn func(context.Context, store) error) error {
	return h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		return fn(ctx, store{pool: h.pool, scope: scope})
	})
}

func (h *harness) admit(req request, candidate *prepared, hook checkpoint) (receipt, error) {
	return h.receiptTx(func(ctx context.Context, s store) (receipt, error) {
		return s.admit(ctx, req, candidate, hook)
	})
}

func (h *harness) receiptTx(fn func(context.Context, store) (receipt, error)) (receipt, error) {
	var staged receipt
	err := h.run(func(ctx context.Context, s store) error {
		var err error
		staged, err = fn(ctx, s)
		return err
	})
	if err != nil {
		return receipt{}, err
	}
	return staged, nil
}

func count(t *testing.T, h *harness, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.other.QueryRow(h.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func expectCount(t *testing.T, h *harness, want int64, query string, args ...any) {
	t.Helper()
	if actual := count(t, h, query, args...); actual != want {
		t.Fatalf("count %d, want %d", actual, want)
	}
}

func expectState(t *testing.T, err error, state string) {
	t.Helper()
	var failure *pgconn.PgError
	if !errors.As(err, &failure) || failure.Code != state || errors.Is(err, database.ErrCommitUnknown) {
		t.Fatalf("want known-abort SQLSTATE %s, got %v", state, err)
	}
}

func gate(t *testing.T) (<-chan struct{}, func()) {
	t.Helper()
	release := make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	t.Cleanup(open)
	return release, open
}

func hold(ctx context.Context, release <-chan struct{}) error {
	select {
	case <-release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type job struct {
	pid    int32
	result <-chan error
}

// A worker owns a separate transaction. SQL inside each callback stays sequential.
func start(t *testing.T, h *harness, fn func(context.Context, store) error) job {
	t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 15*time.Second)
	pid := make(chan int32, 1)
	result := make(chan error, 1)
	exited := make(chan struct{})
	go func() {
		var outcome error
		defer func() {
			if recover() != nil {
				outcome = errors.New("fixture worker panicked; value suppressed")
			}
			result <- outcome
			close(exited)
		}()
		outcome = h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var backend int32
			if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &backend); err != nil {
				return err
			}
			pid <- backend
			return fn(ctx, store{pool: h.pool, scope: scope})
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("fixture worker did not join")
		}
	})
	select {
	case n := <-pid:
		return job{pid: n, result: result}
	case err := <-result:
		t.Fatalf("fixture failed before PID barrier: %v", err)
	case <-ctx.Done():
		t.Fatal("fixture PID barrier timed out")
	}
	return job{}
}

func finish(t *testing.T, h *harness, worker job) error {
	t.Helper()
	select {
	case err := <-worker.result:
		return err
	case <-h.ctx.Done():
		t.Fatal("fixture completion timed out")
	}
	return context.DeadlineExceeded
}

func ready(t *testing.T, h *harness, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-h.ctx.Done():
		t.Fatal("fixture readiness timed out")
	}
}

func blockedBy(t *testing.T, h *harness, waiter, holder job) {
	t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		if err := h.other.QueryRow(ctx, "SELECT $1::int=ANY(pg_blocking_pids($2))", holder.pid, waiter.pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("actual PostgreSQL blocking edge not observed")
		}
	}
}
