package bookdeletion_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestBookTargetRechecksConcurrentDeletion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
	}{
		{name: "commit blocks the next admission", commit: true},
		{name: "rollback leaves the Book eligible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			tx, err := f.db.Other.Begin(f.context)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			var started bool
			defer func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_ = tx.Rollback(cleanup)
				if started {
					select {
					case <-done:
					case <-cleanup.Done():
						t.Error("target lock worker did not join")
					}
				}
			}()

			var holder int32
			if err := tx.QueryRow(f.context, `SELECT pg_backend_pid() FROM trading_accounts WHERE id=$1 FOR UPDATE`, accountID).
				Scan(&holder); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(f.context, `UPDATE trading_books SET status='DELETION_PENDING', deletion_generation=1
WHERE id=$1::text::bigint`, bookID); err != nil {
				t.Fatal(err)
			}

			started = true
			go func() {
				_, err := f.target(ownerID, bookID)
				done <- err
				close(done)
			}()

			waitForBlocker(t, f, holder, "")
			var want error
			if tc.commit {
				want = bookdelete.ErrDeleted
				err = tx.Commit(f.context)
			} else {
				err = tx.Rollback(f.context)
			}
			if err != nil {
				t.Fatal(err)
			}

			select {
			case err := <-done:
				if !errors.Is(err, want) {
					t.Fatalf("unexpected admission after concurrent deletion: %v", err)
				}
			case <-f.context.Done():
				t.Fatal("target lock did not finish")
			}
		})
	}
}

func waitForBlocker(t *testing.T, f fixture, holder int32, event string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(f.context, 6*time.Second)
	defer cancel()
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()

	for {
		var blocked bool
		err := f.db.Pool.QueryRow(ctx, `SELECT EXISTS (
SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1::integer=ANY(pg_blocking_pids(pid))
AND ($2::text='' OR wait_event=$2)
)`, holder, event).Scan(&blocked)
		if err != nil {
			t.Fatal("Book deletion lock observation failed:", err)
		}
		if blocked {
			return
		}

		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("expected transaction lock wait was not observed")
		}
	}
}
