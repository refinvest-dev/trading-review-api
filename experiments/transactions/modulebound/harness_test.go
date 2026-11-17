package modulebound_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis"
	ac "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/analysis/contract"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord"
	rc "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
	workflow "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/workflow/application"
)

var target = rc.Target{
	Actor:   "alice",
	Account: "a",
	Book:    "b",
}

// This test harness acts as bootstrap: only module roots know their own internals.
type harness struct {
	pool     *pgxpool.Pool
	runner   *txscope.Runner
	records  *tradingrecord.Module
	analyses *analysis.Module
}

type action func(context.Context, tradingrecord.Bound, analysis.Bound) error

func setup(t *testing.T) *harness {
	t.Helper()
	db := testdb.Open(t)
	_, err := db.Pool.Exec(context.Background(), schema)
	if err != nil {
		t.Fatal(err)
	}

	return &harness{
		pool:     db.Pool,
		runner:   txscope.New(db.Pool),
		records:  tradingrecord.New(db.Pool),
		analyses: analysis.New(db.Pool),
	}
}

func (h *harness) execute(
	ctx context.Context,
	observe func(context.Context, *txscope.Scope) error,
	fn action,
) error {
	return h.runner.Run(ctx, func(ctx context.Context, s *txscope.Scope) error {
		if observe != nil {
			if err := observe(ctx, s); err != nil {
				return err
			}
		}

		r := h.records.Bind(s)
		a := h.analyses.Bind(s, r.Access, r.Control)
		return fn(ctx, r, a)
	})
}

func publish(t rc.Target, generation int64, key string) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return workflow.Publish(ctx, func(ctx context.Context, fn func(context.Context, rc.Publication, ac.Publication) error) error {
			return fn(ctx, r.Publication, a.Publication)
		}, t, generation, key)
	}
}

func deletion(request string) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return workflow.Delete(ctx, func(ctx context.Context, fn func(context.Context, rc.Deletion, ac.Deletion) error) error {
			return fn(ctx, r.Deletion, a.Deletion)
		}, target, request)
	}
}

func purge(request string) action {
	return func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
		return workflow.Purge(ctx, func(ctx context.Context, fn func(context.Context, ac.Cleanup) error) error {
			return fn(ctx, a.Cleanup)
		}, target, request)
	}
}

func raw(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
	return workflow.DeleteRaw(
		ctx,
		func(ctx context.Context, fn func(context.Context, rc.Raw) error) error { return fn(ctx, r.Raw) },
		target,
		0,
	)
}

func (h *harness) run(fn action) error { return h.execute(context.Background(), nil, fn) }

func number(t *testing.T, h *harness, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func equal(t *testing.T, h *harness, want int64, query string, args ...any) {
	t.Helper()
	if got := number(t, h, query, args...); got != want {
		t.Fatalf("%s: got %d, want %d", query, got, want)
	}
}

func snapshot(t *testing.T, h *harness, request string, want int64) {
	t.Helper()

	for _, query := range []string{
		"SELECT record_count FROM mb_deletions WHERE id=$1",
		"SELECT analysis_count FROM mb_deletions WHERE id=$1",
		"SELECT count(*) FROM mb_record_targets WHERE request_id=$1",
		"SELECT original_count FROM mb_analysis_deletions WHERE request_id=$1",
		"SELECT count(*) FROM mb_analysis_targets WHERE request_id=$1",
	} {
		equal(t, h, want, query, request)
	}
}

type process struct {
	pid   int32
	ready <-chan struct{}
	done  <-chan error
}

func start(t *testing.T, h *harness, fn action, hold <-chan struct{}) process {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	pids := make(chan int32, 1)
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		defer close(done)

		done <- h.execute(ctx, func(ctx context.Context, s *txscope.Scope) error {
			var pid int32
			if err := s.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
				return err
			}

			pids <- pid
			return nil
		}, func(ctx context.Context, r tradingrecord.Bound, a analysis.Bound) error {
			if err := fn(ctx, r, a); err != nil {
				return err
			}

			close(ready)
			if hold == nil {
				return nil
			}

			select {
			case <-hold:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("fixture transaction did not join")
		}
	})

	select {
	case pid := <-pids:
		return process{
			pid:   pid,
			ready: ready,
			done:  done,
		}
	case err := <-done:
		t.Fatalf("transaction did not start: %v", err)
	case <-ctx.Done():
		t.Fatal("transaction startup timed out")
	}

	return process{}
}

func ready(t *testing.T, p process) {
	t.Helper()

	select {
	case <-p.ready:
	case err := <-p.done:
		t.Fatalf("transaction failed before hold: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("transaction hold timed out")
	}
}

func finish(t *testing.T, p process) error {
	t.Helper()

	select {
	case err := <-p.done:
		return err
	case <-time.After(6 * time.Second):
		t.Fatal("transaction completion timed out")
	}

	return fmt.Errorf("completion unavailable")
}

// Wait for the DB's actual blocking relation, never infer ordering from a sleep.
func blocked(t *testing.T, h *harness, waiter, holder process) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		var yes bool
		if err := h.pool.QueryRow(ctx, "SELECT $2::int=ANY(pg_blocking_pids($1::int))", waiter.pid, holder.pid).Scan(&yes); err != nil {
			t.Fatal(err)
		}

		if yes {
			return
		}

		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("expected PostgreSQL lock wait was not observed")
		}
	}
}

const schema = `
CREATE TABLE mb_accounts(id text PRIMARY KEY,owner text NOT NULL,blocked boolean NOT NULL DEFAULT false);
CREATE TABLE mb_books(id text PRIMARY KEY,account text NOT NULL REFERENCES mb_accounts(id),blocked boolean NOT NULL DEFAULT false,generation bigint NOT NULL DEFAULT 0,raw_generation bigint NOT NULL DEFAULT 0,raw_deleted boolean NOT NULL DEFAULT false);
CREATE TABLE mb_revisions(id text PRIMARY KEY,book text NOT NULL REFERENCES mb_books(id));
CREATE TABLE mb_deletions(id text PRIMARY KEY,book text NOT NULL REFERENCES mb_books(id),generation bigint NOT NULL,record_count bigint NOT NULL,analysis_count bigint);
CREATE TABLE mb_record_targets(request_id text NOT NULL REFERENCES mb_deletions(id),id text NOT NULL,PRIMARY KEY(request_id,id));
CREATE TABLE mb_analyses(id text PRIMARY KEY,book text NOT NULL REFERENCES mb_books(id),revision text NOT NULL REFERENCES mb_revisions(id));
CREATE TABLE mb_analysis_deletions(request_id text PRIMARY KEY REFERENCES mb_deletions(id),book text NOT NULL,original_count bigint NOT NULL,purged boolean NOT NULL DEFAULT false);
CREATE TABLE mb_analysis_targets(request_id text NOT NULL REFERENCES mb_analysis_deletions(request_id),id text NOT NULL,PRIMARY KEY(request_id,id));
INSERT INTO mb_accounts(id,owner) VALUES('a','alice'),('z','bob');
INSERT INTO mb_books(id,account) VALUES('b','a'),('c','z');
INSERT INTO mb_revisions(id,book) VALUES('r1','b'),('other-r','c');
INSERT INTO mb_analyses(id,book,revision) VALUES('a1','b','r1'),('other-a','c','other-r');
`
