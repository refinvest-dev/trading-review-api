package accountcreate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type completion struct {
	result command.Result
	err    error
}

type task struct {
	result <-chan completion
	done   <-chan struct{}
}

func launch(fn func() (command.Result, error)) task {
	result := make(chan completion, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)

		r, err := fn()
		result <- completion{r, err}
	}()
	return task{result, done}
}

func join(t *testing.T, task task) completion {
	t.Helper()

	select {
	case r := <-task.result:
		return r
	case <-time.After(8 * time.Second):
		t.Fatal("task did not finish")
		return completion{}
	}
}

func joined(t *testing.T, task task) {
	t.Helper()

	select {
	case <-task.done:
	case <-time.After(8 * time.Second):
		t.Error("task not joined")
	}
}

func latch() (<-chan struct{}, func()) {
	ch := make(chan struct{})
	var once sync.Once
	return ch, func() { once.Do(func() { close(ch) }) }
}

func waitGate(ctx context.Context, ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func pid(t *testing.T, ch <-chan int32) int32 {
	t.Helper()

	select {
	case p := <-ch:
		return p
	case <-time.After(5 * time.Second):
		t.Fatal("backend checkpoint not reached")
		return 0
	}
}

func backend(ctx context.Context, h *harness, scope *database.Scope, out chan<- int32) error {
	var p int32
	if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &p); err != nil {
		return err
	}

	select {
	case out <- p:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func blocked(t *testing.T, h *harness, holder, waiter int32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancel()

	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()

	for {
		var yes bool
		if err := h.other.QueryRow(ctx, "SELECT $1::integer=ANY(pg_blocking_pids($2::integer))", holder, waiter).Scan(&yes); err != nil {
			t.Fatal("blocker observation failed")
		}

		if yes {
			return
		}

		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("expected database blocker not observed")
		}
	}
}

func TestAccountCreationConcurrentSameKey(t *testing.T) {
	for _, different := range []bool{false, true} {
		name := "same input"
		if different {
			name = "different input"
		}

		t.Run(name, func(t *testing.T) {
			h := setup(t)
			gate, release := latch()
			ctx, cancel := context.WithCancel(h.ctx)
			firstPID, secondPID := make(chan int32, 1), make(chan int32, 1)
			leaderService := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != "claim" {
					return nil
				}

				if err := backend(ctx, h, scope, firstPID); err != nil {
					return err
				}

				return waitGate(ctx, gate)
			})
			leader := launch(func() (command.Result, error) { return leaderService.Execute(ctx, request()) })
			defer func() {
				release()
				cancel()
				joined(t, leader)
			}()

			first := pid(t, firstPID)
			followerService := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != "before claim" {
					return nil
				}

				return backend(ctx, h, scope, secondPID)
			})
			c := request()
			if different {
				c.DisplayName = "different payload"
			}

			follower := launch(func() (command.Result, error) { return followerService.Execute(ctx, c) })
			defer func() {
				release()
				cancel()
				joined(t, follower)
			}()

			second := pid(t, secondPID)
			blocked(t, h, first, second)
			release()
			a, b := join(t, leader), join(t, follower)
			if a.err != nil {
				t.Fatal(a.err)
			}

			if different {
				if !errors.Is(b.err, command.ErrConflict) || b.result != (command.Result{}) {
					t.Fatal(b)
				}
			} else if b.err != nil || b.result != a.result {
				t.Fatal("duplicate results diverged", b.err)
			}

			if h.count(t, "SELECT count(*) FROM trading_accounts") != 3 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NOT NULL") != 1 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NULL") != 0 {
				t.Fatal("concurrent key duplicated or left incomplete mapping")
			}
		})
	}
}

func TestAccountCreationReplayWaitsForDeletionAndRechecks(t *testing.T) {
	h := setup(t)
	created, err := h.service(t, nil).Execute(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	gate, release := latch()
	ctx, cancel := context.WithCancel(h.ctx)
	deletionPID, replayPID := make(chan int32, 1), make(chan int32, 1)
	deletion := launch(func() (command.Result, error) {
		err := h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if _, err := scope.Exec(
				ctx,
				h.pool,
				"UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id::text=$1",
				created.ID,
			); err != nil {
				return err
			}

			if _, err := scope.Exec(
				ctx,
				h.pool,
				"INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2::text::bigint,1)",
				owner,
				created.ID,
			); err != nil {
				return err
			}

			if err := backend(ctx, h, scope, deletionPID); err != nil {
				return err
			}

			return waitGate(ctx, gate)
		})
		return command.Result{}, err
	})
	defer func() {
		release()
		cancel()
		joined(t, deletion)
	}()

	deleting := pid(t, deletionPID)
	s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
		if event != "before load" {
			return nil
		}

		return backend(ctx, h, scope, replayPID)
	})
	replay := launch(func() (command.Result, error) { return s.Execute(ctx, request()) })
	defer func() {
		release()
		cancel()
		joined(t, replay)
	}()

	reading := pid(t, replayPID)
	blocked(t, h, deleting, reading)
	release()
	if out := join(t, deletion); out.err != nil {
		t.Fatal(out.err)
	}

	out := join(t, replay)
	if !errors.Is(out.err, command.ErrDeleted) || out.result != (command.Result{}) || h.ids.Load() != 1001 {
		t.Fatal("deleted result replayed", out.err)
	}
}
