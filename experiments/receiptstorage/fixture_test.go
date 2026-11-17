package receiptstorage_test

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

// Every relation is synthetic and lives only in postgres.Open's owned schema.
// IDs/tags stand in for incarnations/crypto capsules; no security is simulated.
const fixtureDDL = `
CREATE TABLE rs_profile (
 id smallint PRIMARY KEY CHECK(id=1), epoch bigint NOT NULL CHECK(epoch>0),
 mode text NOT NULL CHECK(mode IN ('ACTIVE','MAINTENANCE')), version bigint NOT NULL CHECK(version>0));
INSERT INTO rs_profile VALUES(1,1,'ACTIVE',1);
CREATE TABLE rs_control (
 id text PRIMARY KEY, state text NOT NULL CHECK(state IN ('PENDING','FAILED','COMPLETED')),
 revision bigint NOT NULL CHECK(revision>0), eligible_at timestamptz);
INSERT INTO rs_control VALUES('control', 'COMPLETED', 1, clock_timestamp()-interval '1 day');
CREATE TABLE rs_slot (
 incarnation text PRIMARY KEY, owner_id bigint NOT NULL CHECK(owner_id>0), op text NOT NULL,
 mode text NOT NULL CHECK(mode IN ('LIVE','BLOCKED')), version bigint NOT NULL CHECK(version>0),
 txid bigint NOT NULL DEFAULT txid_current(), UNIQUE(incarnation,owner_id,op));
CREATE TABLE rs_lookup (
 epoch bigint NOT NULL, owner_id bigint NOT NULL, op text NOT NULL, tag text NOT NULL,
 incarnation text NOT NULL, PRIMARY KEY(epoch,owner_id,op,tag), UNIQUE(epoch,incarnation),
 FOREIGN KEY(incarnation,owner_id,op) REFERENCES rs_slot(incarnation,owner_id,op) ON DELETE RESTRICT);
CREATE TABLE rs_ledger (
 incarnation text PRIMARY KEY REFERENCES rs_slot(incarnation) ON DELETE RESTRICT,
 decision text NOT NULL CHECK(decision IN ('ACCEPTED','RECORDED_FAILURE','NO_RUN')),
 run_ref text, payload text NOT NULL, txid bigint NOT NULL DEFAULT txid_current(),
 CHECK((decision='NO_RUN' AND run_ref IS NULL) OR
       (decision IN ('ACCEPTED','RECORDED_FAILURE') AND run_ref IS NOT NULL)));
CREATE TABLE rs_diagnostic (
 incarnation text NOT NULL REFERENCES rs_slot(incarnation) ON DELETE RESTRICT,
 id text NOT NULL, payload text NOT NULL, PRIMARY KEY(incarnation,id));
CREATE TABLE rs_binding (
 incarnation text NOT NULL REFERENCES rs_slot(incarnation) ON DELETE RESTRICT,
 control_id text NOT NULL REFERENCES rs_control(id) ON DELETE RESTRICT,
 anchor_revision bigint NOT NULL, mode text NOT NULL CHECK(mode IN ('LIVE','BLOCK_ONLY')),
 PRIMARY KEY(incarnation,control_id));
CREATE TABLE rs_work (
 id text PRIMARY KEY, incarnation text NOT NULL, txid bigint NOT NULL DEFAULT txid_current());
`

type harness struct {
	ctx         context.Context
	pool, other *pgxpool.Pool
	runner      *database.Runner
	key         fixtureKey
}

func setup(t *testing.T) *harness {
	t.Helper()
	db := postgres.Open(t) // Actual DB/loopback verification, unique schema, safe cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	if _, err := db.Pool.Exec(ctx, fixtureDDL); err != nil {
		t.Fatal(err)
	}

	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("transaction cleanup failed; details suppressed") },
	})
	if err != nil {
		t.Fatal(err)
	}

	var version string
	if err := db.Pool.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		t.Fatal(err)
	}

	var lockBytes [8]byte
	if _, err := rand.Read(lockBytes[:]); err != nil {
		t.Fatal(err)
	}

	t.Logf("PostgreSQL %s; READ COMMITTED; disposable integration schema", version)
	return &harness{
		ctx:    ctx,
		pool:   db.Pool,
		other:  db.Other,
		runner: runner,
		key: fixtureKey{
			owner: 7,
			op:    "requestTradingReprocessing",
			tag:   "synthetic-key-a",
			fence: int64(binary.BigEndian.Uint64(lockBytes[:])),
		},
	}
}

func (h *harness) bind(scope *database.Scope) store { return store{pool: h.pool, scope: scope} }

func (h *harness) run(fn func(context.Context, store) error) error {
	return h.runner.Run(h.ctx, func(ctx context.Context, s *database.Scope) error { return fn(ctx, h.bind(s)) })
}

func mustRun(t *testing.T, h *harness, fn func(context.Context, store) error) {
	t.Helper()
	if err := h.run(fn); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, h *harness, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.pool.QueryRow(h.ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func equal(t *testing.T, h *harness, want int64, sql string, args ...any) {
	t.Helper()
	if n := count(t, h, sql, args...); n != want {
		t.Fatalf("fixture count got %d, want %d", n, want)
	}
}

func admitted(t *testing.T, h *harness, incarnation string) {
	t.Helper()
	mustRun(t, h, func(ctx context.Context, s store) error {
		_, err := s.admit(ctx, 1, h.key, incarnation)
		return err
	})
}

func liveSnapshot(t *testing.T, h *harness) {
	t.Helper()
	equal(t, h, 1, "SELECT count(*) FROM rs_slot WHERE mode='LIVE' AND version=1")

	for _, table := range []string{"rs_lookup", "rs_ledger", "rs_diagnostic", "rs_binding"} {
		equal(t, h, 1, "SELECT count(*) FROM "+table)
	}

	equal(t, h, 1, "SELECT count(*) FROM rs_binding WHERE mode='LIVE'")
	equal(t, h, 0, "SELECT count(*) FROM rs_work")
}

func gate() (<-chan struct{}, func()) {
	ch := make(chan struct{})
	var once sync.Once
	return ch, func() { once.Do(func() { close(ch) }) }
}

func hold(ctx context.Context, ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type outcome struct {
	err        error
	panicValue any
}

type job struct {
	pid    int32
	result <-chan outcome
	exited <-chan struct{}
}

// Each job owns an independent Tx and performs callback SQL sequentially.
func start(t *testing.T, h *harness, fn func(context.Context, store) error) job {
	t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 12*time.Second)
	pid := make(chan int32, 1)
	result := make(chan outcome, 1)
	exited := make(chan struct{})
	go func() {
		out := outcome{}
		defer func() {
			out.panicValue = recover()
			result <- out
			close(exited)
		}()

		out.err = h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var n int32
			if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &n); err != nil {
				return err
			}

			pid <- n
			return fn(ctx, h.bind(scope))
		})
	}()
	t.Cleanup(func() {
		cancel()

		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			t.Error("fixture transaction failed to join")
		}
	})

	select {
	case n := <-pid:
		return job{
			pid:    n,
			result: result,
			exited: exited,
		}
	case out := <-result:
		t.Fatalf("fixture transaction failed before PID: %v", out.err)
	case <-ctx.Done():
		t.Fatal("fixture PID barrier timed out")
	}

	return job{}
}

func finish(t *testing.T, h *harness, j job) error {
	t.Helper()

	select {
	case out := <-j.result:
		if out.panicValue != nil {
			t.Fatalf("unexpected fixture panic: %v", out.panicValue)
		}

		return out.err
	case <-h.ctx.Done():
		t.Fatal("fixture completion timed out")
	}

	return errors.New("unreachable fixture timeout")
}

func ready(t *testing.T, h *harness, ch <-chan struct{}) {
	t.Helper()

	select {
	case <-ch:
	case <-h.ctx.Done():
		t.Fatal("fixture readiness timed out")
	}
}

func blockedBy(t *testing.T, h *harness, waiter, holder job) {
	t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancel()

	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()

	for {
		var blocked bool
		if err := h.pool.QueryRow(ctx, "SELECT $2::int=ANY(pg_blocking_pids($1::int))", waiter.pid, holder.pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}

		if blocked {
			return
		}

		select {
		case <-waiter.exited:
			t.Fatal("waiter finished before its actual blocker was observed")
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("expected pg_blocking_pids relationship was not observed")
		}
	}
}

func requireError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func stepError(step string) error { return fmt.Errorf("synthetic failure at %s", step) }
