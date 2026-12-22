package bookdeletion_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	recorddeletion "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

func TestPrepareBookWaitsForSameKeyDecision(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
	}{
		{name: "commit replays the winner", commit: true},
		{name: "rollback releases the key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupWorkflow(t)
			f.seedLegacyReceipt(t)
			f.exec(t, `DELETE FROM trading_idempotency WHERE request_key='legacy'`)
			f.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
			cmd := bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"}
			rollback := errors.New("rollback fixture")

			holder := make(chan int32, 1)
			leaderFinished := make(chan error, 1)
			release := make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer func() {
				unblock()
				_ = receive(t, leaderFinished)
			}()

			go func() {
				defer close(leaderFinished)
				leaderFinished <- f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
					first, err := deletion.PrepareBook(ctx, recorddeletion.BindBook(f.db.Pool, scope), cmd, 7)
					if err != nil {
						return err
					}
					if first.Target == nil {
						return errors.New("leader did not prepare a new target")
					}
					var pid int32
					if err := scope.Scan(ctx, f.db.Pool, `SELECT pg_backend_pid()`, nil, &pid); err != nil {
						return err
					}
					holder <- pid
					<-release

					// Stand in for only the future final mapping write, in this disposable schema.
					_, err = scope.Exec(ctx, f.db.Pool, `INSERT INTO trading_idempotency VALUES
(9007199254740993,'deleteTradingBook','legacy',$1,$2)`, legacyFingerprint, requestID)
					if err == nil && !tc.commit {
						return rollback
					}
					return err
				})
			}()

			var pid int32
			select {
			case pid = <-holder:
			case <-time.After(6 * time.Second):
				t.Fatal("leader did not acquire the key")
			}

			// Another key in the same owner namespace may be fenced independently.
			ctx, cancel := context.WithTimeout(f.context, 2*time.Second)
			other := cmd
			other.Key = "other"
			err := f.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
				return recorddeletion.BindBook(f.db.Pool, scope).LockKey(ctx, other)
			})
			cancel()
			if err != nil {
				t.Fatalf("unrelated key was blocked: %v", err)
			}

			type completion struct {
				result deletion.BookPreparation
				err    error
			}
			follower := make(chan completion, 1)
			followerDone := make(chan struct{})
			defer func() {
				unblock()
				select {
				case <-followerDone:
				case <-time.After(6 * time.Second):
					t.Error("follower did not finish")
				}
			}()
			go func() {
				defer close(followerDone)
				result, err := f.prepare(cmd, 7)
				follower <- completion{result: result, err: err}
			}()
			waitForBlocker(t, f, pid, "advisory")
			unblock()
			var wantLeader error
			var wantMappings int
			if tc.commit {
				wantMappings = 1
			} else {
				wantLeader = rollback
			}
			if err := receive(t, leaderFinished); !errors.Is(err, wantLeader) {
				t.Fatalf("unexpected leader result: %v", err)
			}

			select {
			case out := <-follower:
				if out.err != nil {
					t.Fatal(out.err)
				}
				if tc.commit && (out.result.Existing == nil || out.result.Existing.ID != requestID || out.result.Target != nil) {
					t.Fatalf("follower missed the committed receipt: %+v", out.result)
				}
				if !tc.commit && (out.result.Target == nil || out.result.Existing != nil) {
					t.Fatalf("follower could not proceed after rollback: %+v", out.result)
				}
			case <-time.After(6 * time.Second):
				t.Fatal("follower did not observe the key decision")
			}

			var mappings int
			if err := f.db.Pool.QueryRow(f.context, `SELECT count(*) FROM trading_idempotency`).Scan(&mappings); err != nil || mappings != wantMappings {
				t.Fatalf("unexpected mapping writes: %d, %v", mappings, err)
			}
		})
	}
}
