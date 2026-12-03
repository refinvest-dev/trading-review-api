package importcreate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
)

func TestBookScopeWaitsForDeletionDecision(t *testing.T) {
	tests := []struct {
		name           string
		changeStatus   bool
		writeTombstone bool
		replay         bool
		rollback       bool
	}{
		{name: "committed status rejects new admission", changeStatus: true},
		{name: "committed tombstone rejects replay even with active row", writeTombstone: true, replay: true},
		{name: "rolled back status and tombstone allow admission", changeStatus: true, writeTombstone: true, rollback: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			create := h.creator(t, nil)
			cmd := request()
			if _, err := create(h.ctx, cmd); err != nil {
				t.Fatal("seed existing ImportSession:", err)
			}
			if !tc.replay {
				cmd.Key = "while-book-is-locked"
			}

			ctx, cancel := context.WithCancel(h.ctx)
			tx, err := h.other.Begin(ctx)
			if err != nil {
				cancel()
				t.Fatal(err)
			}

			result := make(chan error, 1)
			done := make(chan struct{})
			started := false
			defer func() {
				cancel()
				cleanup, release := context.WithTimeout(context.Background(), 3*time.Second)
				defer release()
				_ = tx.Rollback(cleanup)
				if started {
					select {
					case <-done:
					case <-cleanup.Done():
						t.Error("Import worker did not join")
					}
				}
			}()

			// Model only the Book row/tombstone part of the deletion transaction.
			_, err = tx.Exec(ctx, `SELECT a.id FROM trading_accounts a
JOIN trading_books b ON b.account_id=a.id AND b.owner_member_id=a.owner_member_id
WHERE b.id=$1 AND b.owner_member_id=$2 FOR UPDATE OF a`, bookID, owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `SELECT id FROM trading_books WHERE id=$1 AND owner_member_id=$2 FOR UPDATE`,
				bookID, owner); err != nil {
				t.Fatal(err)
			}
			if tc.changeStatus {
				_, err = tx.Exec(ctx, `UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1
WHERE id=$1 AND owner_member_id=$2`, bookID, owner)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.writeTombstone {
				_, err = tx.Exec(ctx, `INSERT INTO trading_deleted_resources(owner_member_id,target_type,target_id,deletion_request_id)
VALUES ($1,'TRADING_BOOK',$2,1)`, owner, bookID)
				if err != nil {
					t.Fatal(err)
				}
			}

			var holder int32
			if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&holder); err != nil {
				t.Fatal(err)
			}

			started = true
			go func() {
				defer close(done)
				_, err := create(ctx, cmd)
				result <- err
			}()
			waitForBookScopeBlocker(t, ctx, h, holder, result)

			wantCount := 1
			if tc.rollback {
				err = tx.Rollback(ctx)
				wantCount = 2
			} else {
				err = tx.Commit(ctx)
			}
			if err != nil {
				t.Fatal(err)
			}

			select {
			case err := <-result:
				if tc.rollback && err != nil {
					t.Fatal("rollback left the Book blocked:", err)
				}
				if !tc.rollback && !errors.Is(err, command.ErrDeleted) {
					t.Fatal("committed Book deletion did not block Import:", err)
				}
			case <-ctx.Done():
				t.Fatal("Import did not finish after the deletion decision")
			}

			if count(t, h, "trading_import_sessions") != wantCount || count(t, h, "trading_idempotency") != wantCount {
				t.Fatal("deletion decision and Import persistence disagree")
			}
		})
	}
}

func waitForBookScopeBlocker(t *testing.T, ctx context.Context, h *harness, holder int32, result <-chan error) int32 {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()

	for {
		var pid int32
		err := h.pool.QueryRow(ctx, `SELECT COALESCE(min(pid),0)
FROM pg_stat_activity WHERE datname=current_database()
AND $1::integer=ANY(pg_blocking_pids(pid))`, holder).Scan(&pid)
		if err != nil {
			t.Fatal("observe the Book scope lock:", err)
		}
		if pid != 0 {
			return pid
		}

		select {
		case err := <-result:
			t.Fatal("Import completed before waiting for the deletion decision:", err)
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("expected Book scope lock wait not observed")
		}
	}
}
