package bookcreate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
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

func TestBookConcurrentKeyNamespace(t *testing.T) {
	for _, mode := range []string{"same", "name", "zone", "parent"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			gate, release := latch()
			ctx, cancel := context.WithCancel(h.ctx)
			leaderPID, followerPID := make(chan int32, 1), make(chan int32, 1)
			leaderService := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != "claim" {
					return nil
				}

				if err := backend(ctx, h, scope, leaderPID); err != nil {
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

			holder := pid(t, leaderPID)
			followerService := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
				if event != "before claim" {
					return nil
				}

				return backend(ctx, h, scope, followerPID)
			})
			cmd := request()

			switch mode {
			case "name":
				cmd.DisplayName = "different"
			case "zone":
				cmd.ReviewTimezone = "UTC"
			case "parent":
				cmd.AccountID = "9223372036854775806"
			}

			follower := launch(func() (command.Result, error) { return followerService.Execute(ctx, cmd) })
			defer func() {
				release()
				cancel()
				joined(t, follower)
			}()

			waiter := pid(t, followerPID)
			blocked(t, h, holder, waiter)
			release()
			first, second := join(t, leader), join(t, follower)
			if first.err != nil {
				t.Fatal(first.err)
			}

			if mode == "same" {
				if second.err != nil || second.result != first.result {
					t.Fatal("same key diverged", second.err)
				}
			} else if !errors.Is(second.err, command.ErrConflict) || second.result != (command.Result{}) {
				t.Fatal(second)
			}

			if h.count(t, "SELECT count(*) FROM trading_books") != 3 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NOT NULL") != 1 ||
				h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NULL") != 0 {
				t.Fatal("unique namespace did not converge")
			}
		})
	}
}

func TestBookDeletionFirstBlocksCreation(t *testing.T) {
	h := setup(t)
	gate, release := latch()
	ctx, cancel := context.WithCancel(h.ctx)
	deletePID, createPID := make(chan int32, 1), make(chan int32, 1)
	deletion := launch(func() (command.Result, error) {
		err := h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if _, err := scope.Exec(
				ctx,
				h.pool,
				"UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1",
				parentID,
			); err != nil {
				return err
			}

			if _, err := scope.Exec(ctx, h.pool, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID); err != nil {
				return err
			}

			if err := backend(ctx, h, scope, deletePID); err != nil {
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

	holder := pid(t, deletePID)
	s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
		if event != "before parent" {
			return nil
		}

		return backend(ctx, h, scope, createPID)
	})
	creation := launch(func() (command.Result, error) { return s.Execute(ctx, request()) })
	defer func() {
		release()
		cancel()
		joined(t, creation)
	}()

	waiter := pid(t, createPID)
	blocked(t, h, holder, waiter)
	release()
	if out := join(t, deletion); out.err != nil {
		t.Fatal(out.err)
	}

	out := join(t, creation)
	if !errors.Is(out.err, command.ErrDeleted) || out.result != (command.Result{}) || h.ids.Load() != 1000 {
		t.Fatal("deleted parent admitted a Book", out.err)
	}

	h.unchanged(t)
}

func TestBookCreationFirstAppearsInDeletionInventory(t *testing.T) {
	h := setup(t)
	gate, release := latch()
	ctx, cancel := context.WithCancel(h.ctx)
	createPID, deletePID := make(chan int32, 1), make(chan int32, 1)
	s := h.service(t, func(ctx context.Context, scope *database.Scope, event string) error {
		if event != "insert" {
			return nil
		}

		if err := backend(ctx, h, scope, createPID); err != nil {
			return err
		}

		return waitGate(ctx, gate)
	})
	creation := launch(func() (command.Result, error) { return s.Execute(ctx, request()) })
	defer func() {
		release()
		cancel()
		joined(t, creation)
	}()

	holder := pid(t, createPID)
	var inventory int64
	deletion := launch(func() (command.Result, error) {
		err := h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if err := backend(ctx, h, scope, deletePID); err != nil {
				return err
			}

			if _, err := scope.Exec(
				ctx,
				h.pool,
				"UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1",
				parentID,
			); err != nil {
				return err
			}
			// A new statement after the parent-lock wait must include the just-committed child.
			if err := scope.Scan(ctx, h.pool, "SELECT count(*) FROM trading_books WHERE account_id=$1", []any{parentID}, &inventory); err != nil {
				return err
			}

			_, err := scope.Exec(ctx, h.pool, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID)
			return err
		})
		return command.Result{}, err
	})
	defer func() {
		release()
		cancel()
		joined(t, deletion)
	}()

	waiter := pid(t, deletePID)
	blocked(t, h, holder, waiter)
	release()
	if out := join(t, creation); out.err != nil {
		t.Fatal(out.err)
	}

	if out := join(t, deletion); out.err != nil {
		t.Fatal(out.err)
	}

	if inventory != 1 {
		t.Fatal("deletion inventory missed committed child", inventory)
	}

	if out, err := h.service(t, nil).Execute(h.ctx, request()); !errors.Is(err, command.ErrDeleted) ||
		out != (command.Result{}) {
		t.Fatal("parent deletion allowed replay", err)
	}
}
