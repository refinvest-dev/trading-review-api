package booklist_test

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

type completion struct {
	page query.BookPage
	err  error
}

type runningRead struct {
	result <-chan completion
	done   <-chan struct{}
	pid    <-chan int32
}

func startRead(t *testing.T, h *harness, ctx context.Context) runningRead {
	t.Helper()
	result := make(chan completion, 1)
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
		result <- completion{page: page, err: err}
	}()

	return runningRead{
		result: result,
		done:   done,
		pid:    pid,
	}
}

func awaitRead(t *testing.T, r runningRead) completion {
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
		return completion{}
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
		err := h.other.QueryRow(ctx, "SELECT $1::integer=ANY(pg_blocking_pids($2::integer))", holder, reader).Scan(&blocked)
		if err != nil {
			t.Fatal("blocker observation failed", err)
		}

		if blocked {
			return
		}

		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("reader never blocked on fixture gate")
		}
	}
}

func rollbackFixture(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_ = tx.Rollback(ctx)
}

// The owned fixture view blocks inside the real SELECT after its snapshot starts.
// Production Reader SQL receives neither a test hook nor an advisory/row lock.
func snapshotGate(t *testing.T, h *harness, relation string) (pgx.Tx, int32) {
	t.Helper()
	base := ""

	switch relation {
	case "trading_accounts":
		base = "account_rows"
	case "trading_books":
		base = "book_rows"
	default:
		t.Fatal("unsupported fixture relation")
	}

	key := time.Now().UnixNano()
	quotedRelation := pgx.Identifier{relation}.Sanitize()
	quotedBase := pgx.Identifier{base}.Sanitize()
	h.exec(t, fmt.Sprintf(`
        ALTER TABLE %s RENAME TO %s;
        CREATE FUNCTION book_list_gate(bigint) RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
        BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN true; END $$;
        CREATE VIEW %s AS SELECT a.* FROM %s a WHERE book_list_gate(a.id);
    `, quotedRelation, quotedBase, key, quotedRelation, quotedBase))

	holder, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { rollbackFixture(holder) })

	var pid int32
	err = holder.QueryRow(h.ctx, "SELECT pg_backend_pid() FROM (SELECT pg_advisory_xact_lock($1)) gate", key).Scan(&pid)
	if err != nil {
		t.Fatal(err)
	}

	return holder, pid
}

func guardReadCleanup(t *testing.T, r runningRead, cancel context.CancelFunc, holder pgx.Tx) {
	t.Helper()
	t.Cleanup(func() {
		cancel()
		rollbackFixture(holder)

		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			t.Error("reader cleanup not joined")
		}
	})
}

func TestBookListParentSnapshotDuringDeletion(t *testing.T) {
	for _, mode := range []string{"tombstone", "deletion state", "purged proof"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			holder, pid := snapshotGate(t, h, "trading_accounts")
			ctx, cancel := context.WithCancel(h.ctx)
			defer cancel()

			running := startRead(t, h, ctx)
			guardReadCleanup(t, running, cancel, holder)
			waitBlocked(t, h, pid, running)

			writer, err := h.other.Begin(h.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer rollbackFixture(writer)

			switch mode {
			case "tombstone", "purged proof":
				_, err = writer.Exec(h.ctx, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID)
				if err != nil {
					t.Fatal(err)
				}

				if mode == "purged proof" {
					if _, err := writer.Exec(h.ctx, "DELETE FROM trading_books WHERE account_id=$1", parentID); err != nil {
						t.Fatal(err)
					}

					if _, err := writer.Exec(h.ctx, "DELETE FROM account_rows WHERE id=$1", parentID); err != nil {
						t.Fatal(err)
					}
				}
			case "deletion state":
				_, err = writer.Exec(h.ctx, "UPDATE account_rows SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", parentID)
				if err != nil {
					t.Fatal(err)
				}
			}

			if err := writer.Commit(h.ctx); err != nil {
				t.Fatal(err)
			}

			if err := holder.Rollback(h.ctx); err != nil {
				t.Fatal(err)
			}

			old := awaitRead(t, running)
			if old.err != nil ||
				old.page.Total != 1 ||
				!reflect.DeepEqual(ids(old.page), []string{"9223372036854775807"}) {
				t.Fatal("parent/items/count mixed snapshots", old.page, old.err)
			}

			current, err := h.lister(t)(h.ctx, request(0, 20))
			if !errors.Is(err, query.ErrDeleted) || !reflect.DeepEqual(current, query.BookPage{}) {
				t.Fatal("new statement bypassed parent deletion", current, err)
			}
		})
	}
}

func TestBookListChildSnapshotDuringWrites(t *testing.T) {
	modes := []string{"insert", "book tombstone", "book deleting", "book archived", "parent deleting"}

	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			holder, pid := snapshotGate(t, h, "trading_books")
			ctx, cancel := context.WithCancel(h.ctx)
			defer cancel()

			running := startRead(t, h, ctx)
			guardReadCleanup(t, running, cancel, holder)
			waitBlocked(t, h, pid, running)

			switch mode {
			case "insert":
				_, err := h.other.Exec(
					h.ctx,
					`INSERT INTO book_rows(
                    id,account_id,owner_member_id,venue,display_name,product_family,position_mode,
                    settlement_asset,review_timezone,status,created_at,updated_at
                ) VALUES(9007199254741001,$1,$2,'BINANCE','concurrent','LINEAR_PERPETUAL','ONE_WAY','USDT','UTC','ACTIVE',$3,$3)`,
					parentID,
					owner,
					metadata.Add(time.Hour),
				)
				if err != nil {
					t.Fatal(err)
				}
			case "book tombstone":
				if _, err := h.other.Exec(h.ctx, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_BOOK',$2,1)", owner, bookID); err != nil {
					t.Fatal(err)
				}
			case "book deleting":
				if _, err := h.other.Exec(h.ctx, "UPDATE book_rows SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", bookID); err != nil {
					t.Fatal(err)
				}
			case "book archived":
				if _, err := h.other.Exec(h.ctx, "UPDATE book_rows SET status='ARCHIVED' WHERE id=$1", bookID); err != nil {
					t.Fatal(err)
				}
			case "parent deleting":
				if _, err := h.other.Exec(h.ctx, "UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", parentID); err != nil {
					t.Fatal(err)
				}
			}

			if err := holder.Rollback(h.ctx); err != nil {
				t.Fatal(err)
			}

			old := awaitRead(t, running)
			if old.err != nil ||
				old.page.Total != 1 ||
				len(old.page.Items) != 1 ||
				old.page.Items[0].Status != "ACTIVE" {
				t.Fatal("child/items/count mixed snapshots", old.page, old.err)
			}

			current, err := h.lister(t)(h.ctx, request(0, 20))

			switch mode {
			case "parent deleting":
				if !errors.Is(err, query.ErrDeleted) || !reflect.DeepEqual(current, query.BookPage{}) {
					t.Fatal(current, err)
				}
			case "insert":
				if err != nil ||
					current.Total != 2 ||
					!reflect.DeepEqual(ids(current), []string{"9007199254741001", "9223372036854775807"}) {
					t.Fatal(current, err)
				}
			case "book archived":
				if err != nil || current.Total != 1 || len(current.Items) != 1 || current.Items[0].Status != "ARCHIVED" {
					t.Fatal(current, err)
				}
			default:
				if err != nil || current.Total != 0 || current.Items == nil || len(current.Items) != 0 {
					t.Fatal(current, err)
				}
			}
		})
	}
}

func TestBookListCancellationReturnsNoPartialPage(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			var cleanupErr error
			h.runner, _ = database.NewRunner(h.pool, database.Options{
				CleanupTimeout: time.Second,
				ObserveCleanup: func(err error) { cleanupErr = err },
			})
			holder, pid := snapshotGate(t, h, "trading_books")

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
			if !errors.Is(result.err, want) || !reflect.DeepEqual(result.page, query.BookPage{}) {
				t.Fatal(result.page, result.err)
			}
			if errors.Is(result.err, database.ErrRollbackCleanup) != (cleanupErr != nil) {
				t.Fatal("cleanup observation/cause mismatch", result.err)
			}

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

			current, err := h.lister(t)(h.ctx, request(0, 20))
			if err != nil || current.Total != 1 {
				t.Fatal("pool unusable after cancellation", current, err)
			}
		})
	}
}
