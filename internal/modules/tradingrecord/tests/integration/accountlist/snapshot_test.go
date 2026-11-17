package accountlist_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

type readCompletion struct {
	page query.AccountPage
	err  error
}

type runningRead struct {
	result <-chan readCompletion
	done   <-chan struct{}
	pid    <-chan int32
}

func startRead(t *testing.T, h *harness, ctx context.Context) runningRead {
	t.Helper()
	result := make(chan readCompletion, 1)
	done := make(chan struct{})
	pid := make(chan int32, 1)
	service := h.service(t, func(ctx context.Context, scope *database.Scope) error {
		var backend int32
		if err := scope.Scan(ctx, h.pool, "SELECT pg_backend_pid()", nil, &backend); err != nil {
			return err
		}

		pid <- backend
		return nil
	})
	go func() {
		defer close(done)

		page, err := service.Execute(ctx, request(0, 20))
		result <- readCompletion{page, err}
	}()
	return runningRead{result, done, pid}
}

func awaitRead(t *testing.T, r runningRead) readCompletion {
	t.Helper()

	select {
	case result := <-r.result:
		select {
		case <-r.done:
		case <-time.After(time.Second):
			t.Fatal("reader goroutine not joined")
		}

		return result
	case <-time.After(6 * time.Second):
		t.Fatal("reader did not complete")
		return readCompletion{}
	}
}

func waitBlocked(t *testing.T, h *harness, holder int32, r runningRead) {
	t.Helper()
	var reader int32

	select {
	case reader = <-r.pid:
	case <-time.After(4 * time.Second):
		t.Fatal("reader backend not reached")
	}

	ctx, cancel := context.WithTimeout(h.ctx, 4*time.Second)
	defer cancel()

	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()

	for {
		var blocked bool
		if err := h.other.QueryRow(ctx, "SELECT $1::integer=ANY(pg_blocking_pids($2::integer))", holder, reader).Scan(&blocked); err != nil {
			t.Fatal("blocker observation failed", err)
		}

		if blocked {
			return
		}

		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("reader never blocked on test gate")
		}
	}
}

// A fixture-only view/function blocks inside the real Reader SELECT after its
// statement snapshot is established. Runtime SQL receives no test hook or sleep.
func snapshotGate(t *testing.T, h *harness) (pgx.Tx, int32) {
	t.Helper()
	key := time.Now().UnixNano()
	h.exec(t, fmt.Sprintf(`ALTER TABLE trading_accounts RENAME TO account_rows;
CREATE FUNCTION account_list_gate(bigint) RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN true; END $$;
CREATE VIEW trading_accounts AS SELECT a.* FROM account_rows a WHERE account_list_gate(a.id);`, key))
	holder, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	var pid int32
	if err = holder.QueryRow(h.ctx, "SELECT pg_backend_pid() FROM (SELECT pg_advisory_xact_lock($1)) gate", key).Scan(&pid); err != nil {
		t.Fatal(err)
	}

	return holder, pid
}

func guardReadCleanup(t *testing.T, r runningRead, cancel context.CancelFunc, holder pgx.Tx) {
	t.Helper()
	t.Cleanup(func() {
		cancel()
		_ = holder.Rollback(context.Background())

		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			t.Error("reader cleanup not joined")
		}
	})
}

func TestAccountListSingleSnapshotDuringConcurrentWrites(t *testing.T) {
	for _, mode := range []string{"insert", "tombstone", "deletion state"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			h.add(t, 9007199254741001, "ACTIVE", storedTime)
			holder, pid := snapshotGate(t, h)
			ctx, cancel := context.WithCancel(h.ctx)
			defer cancel()

			running := startRead(t, h, ctx)
			guardReadCleanup(t, running, cancel, holder)
			waitBlocked(t, h, pid, running)
			// A separate connection commits while the reader's outer SELECT is blocked.
			switch mode {
			case "insert":
				if _, err := h.other.Exec(h.ctx, `INSERT INTO account_rows(id,owner_member_id,venue,display_name,status,created_at,updated_at)
VALUES(9007199254741002,$1,'BINANCE','concurrent','ACTIVE',$2,$2)`, owner, storedTime.Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			case "tombstone":
				if _, err := h.other.Exec(h.ctx, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',9223372036854775806,1)", owner); err != nil {
					t.Fatal(err)
				}
			case "deletion state":
				if _, err := h.other.Exec(h.ctx, "UPDATE account_rows SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806"); err != nil {
					t.Fatal(err)
				}
			}

			if err := holder.Rollback(h.ctx); err != nil {
				t.Fatal(err)
			}

			old := awaitRead(t, running)
			if old.err != nil ||
				old.page.Total != 2 ||
				!reflect.DeepEqual(ids(old.page), []string{"9223372036854775806", "9007199254741001"}) {
				t.Fatal("mixed snapshot", old.page, old.err)
			}

			current, err := h.module(t, allowFixtureOwner)(h.ctx, request(0, 20))
			if err != nil {
				t.Fatal(err)
			}

			if mode == "insert" {
				if current.Total != 3 ||
					!reflect.DeepEqual(ids(current), []string{"9007199254741002", "9223372036854775806", "9007199254741001"}) {
					t.Fatal("new snapshot missed insert", current)
				}
			} else if current.Total != 1 || !reflect.DeepEqual(ids(current), []string{"9007199254741001"}) {
				t.Fatal("new snapshot bypassed deletion", current)
			}
		})
	}
}

func TestAccountListCancellationClosesBlockedRead(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			var cleanupErr error
			h.runner, _ = database.NewRunner(h.pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(err error) { cleanupErr = err }})
			holder, pid := snapshotGate(t, h)
			ctx, cancel := context.WithCancel(h.ctx)
			want := context.Canceled
			if mode == "deadline" {
				cancel()
				ctx, cancel = context.WithTimeout(h.ctx, 2*time.Second)
				want = context.DeadlineExceeded
			}
			defer cancel()

			running := startRead(t, h, ctx)
			guardReadCleanup(t, running, cancel, holder)
			waitBlocked(t, h, pid, running)
			if mode == "cancel" {
				cancel()
			}

			result := awaitRead(t, running)
			if !errors.Is(result.err, want) || !reflect.DeepEqual(result.page, query.AccountPage{}) {
				t.Fatal("cancelled read became success", result.page, result.err)
			}
			if errors.Is(result.err, database.ErrRollbackCleanup) != (cleanupErr != nil) {
				t.Fatal("cleanup observation/cause mismatch", result.err)
			}
			// A cancelled pgx connection can be destroyed asynchronously. Observe
			// eventual pool release instead of mistaking the transient stat for a leak.
			releaseCtx, releaseCancel := context.WithTimeout(h.ctx, 4*time.Second)
			defer releaseCancel()

			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()

			for h.pool.Stat().AcquiredConns() != 0 {
				select {
				case <-tick.C:
				case <-releaseCtx.Done():
					t.Fatal("cancelled read leaked connection")
				}
			}

			if err := holder.Rollback(h.ctx); err != nil {
				t.Fatal(err)
			}

			current, err := h.module(t, allowFixtureOwner)(h.ctx, request(0, 20))
			if err != nil || current.Total != 1 {
				t.Fatal("pool unusable after cancel", current, err)
			}
		})
	}
}
