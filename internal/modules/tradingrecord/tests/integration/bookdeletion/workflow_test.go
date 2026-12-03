package bookdeletion_test

import (
	"context"
	_ "embed"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/workflow/application/deletion"
)

//go:embed testdata/member-authority-book-delete-candidate.sql
var bookDeleteMemberCandidate string

func setupWorkflow(t *testing.T) fixture {
	t.Helper()
	f := setup(t)
	f.exec(t, `
CREATE TABLE auth_authority_policy (singleton smallint PRIMARY KEY, schema_version smallint NOT NULL, ready boolean NOT NULL);
CREATE TABLE auth_authority_callers (
    caller_id text PRIMARY KEY, enabled boolean NOT NULL, ingress boolean NOT NULL, authority boolean NOT NULL,
    book_create_allowed boolean NOT NULL, book_delete_allowed boolean NOT NULL DEFAULT FALSE
);
CREATE TABLE auth_member_access (
    member_id bigint PRIMARY KEY REFERENCES members(id), allowed boolean NOT NULL, revision bigint NOT NULL
);
INSERT INTO auth_authority_policy VALUES (1,1,TRUE);
INSERT INTO auth_authority_callers (caller_id,enabled,ingress,authority,book_create_allowed) VALUES
    ('core-api',TRUE,TRUE,FALSE,TRUE),('trading-review-api',TRUE,FALSE,TRUE,FALSE);
INSERT INTO auth_member_access VALUES (9007199254740993,TRUE,7);
`)
	f.exec(t, bookDeleteMemberCandidate)
	return f
}

func (f fixture) prepare(cmd bookdelete.Command, revision int64) (deletion.BookPreparation, error) {
	var result deletion.BookPreparation
	err := f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
		var err error
		result, err = deletion.PrepareBook(ctx, f.module.BindBookDeletion(scope), cmd, revision)
		return err
	})
	return result, err
}

func TestPrepareBookRequiresItsOwnAuthorityForReplayAndNewKey(t *testing.T) {
	f := setupWorkflow(t)
	f.seedLegacyReceipt(t)
	cmd := bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"}

	if result, err := f.prepare(cmd, 7); !errors.Is(err, bookdelete.ErrAuthorityDenied) || result.Existing != nil {
		t.Fatalf("Book creation permission allowed deletion replay: %+v, %v", result, err)
	}
	f.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE, book_create_allowed=FALSE WHERE caller_id='core-api'`)
	if _, err := f.prepare(cmd, 6); !errors.Is(err, bookdelete.ErrAuthorityUnavailable) {
		t.Fatalf("stale Member revision accepted: %v", err)
	}
	if result, err := f.prepare(cmd, 7); err != nil || result.Existing == nil || result.Existing.ID != requestID || result.Target != nil {
		t.Fatalf("authorized replay unavailable: %+v, %v", result, err)
	}
	cmd.Key = "new"
	if result, err := f.prepare(cmd, 7); err != nil || result.Target == nil || result.Existing != nil {
		t.Fatalf("authorized new key not prepared: %+v, %v", result, err)
	}
	var count int
	if err := f.db.Pool.QueryRow(f.context, `SELECT count(*) FROM trading_idempotency`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("preparation persisted a placeholder key: %d, %v", count, err)
	}

	f.exec(t, `UPDATE auth_authority_policy SET ready=FALSE WHERE singleton=1`)
	if _, err := f.prepare(cmd, 7); !errors.Is(err, bookdelete.ErrAuthorityUnavailable) {
		t.Fatalf("unready authority policy accepted: %v", err)
	}
}

func TestPrepareBookWithoutAuthorityFunctionFailsClosed(t *testing.T) {
	f := setup(t)
	f.seedLegacyReceipt(t)
	result, err := f.prepare(bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "legacy"}, 7)
	if !errors.Is(err, bookdelete.ErrAuthorityUnavailable) || result.Existing != nil {
		t.Fatalf("missing authority returned a receipt: %+v, %v", result, err)
	}
}

func TestPrepareBookObservesMemberBlockCommittedWhileWaiting(t *testing.T) {
	f := setupWorkflow(t)
	f.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
	tx, err := f.db.Other.Begin(f.context)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var holder int32
	if err := tx.QueryRow(f.context, `SELECT pg_backend_pid()`).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(f.context, `UPDATE auth_member_access SET allowed=FALSE, revision=8 WHERE member_id=9007199254740993`); err != nil {
		t.Fatal(err)
	}

	finished := make(chan error, 1)
	defer func() {
		_ = tx.Rollback(context.Background())
		_ = receive(t, finished)
	}()
	go func() {
		defer close(finished)
		_, err := f.prepare(bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "new"}, 7)
		finished <- err
	}()
	waitForBlocker(t, f, holder, "")
	if err := tx.Commit(f.context); err != nil {
		t.Fatal(err)
	}
	if err := receive(t, finished); !errors.Is(err, bookdelete.ErrAuthorityDenied) {
		t.Fatalf("Member block did not win: %v", err)
	}
}

func TestPrepareBookHoldsMemberAuthorityUntilTransactionEnd(t *testing.T) {
	f := setupWorkflow(t)
	f.exec(t, `UPDATE auth_authority_callers SET book_delete_allowed=TRUE WHERE caller_id='core-api'`)
	holder := make(chan int32, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	goFinished := make(chan error, 1)
	defer func() {
		unblock()
		_ = receive(t, goFinished)
	}()
	cmd := bookdelete.Command{OwnerID: ownerID, BookID: bookID, Key: "new"}
	go func() {
		defer close(goFinished)
		goFinished <- f.runner.Run(f.context, func(ctx context.Context, scope *database.Scope) error {
			if _, err := deletion.PrepareBook(ctx, f.module.BindBookDeletion(scope), cmd, 7); err != nil {
				return err
			}
			var pid int32
			if err := scope.Scan(ctx, f.db.Pool, `SELECT pg_backend_pid()`, nil, &pid); err != nil {
				return err
			}
			holder <- pid
			<-release
			return nil
		})
	}()

	var pid int32
	select {
	case pid = <-holder:
	case <-time.After(5 * time.Second):
		t.Fatal("Go did not lock its Member")
	}
	blockFinished := make(chan error, 1)
	defer func() {
		unblock()
		_ = receive(t, blockFinished)
	}()
	go func() {
		defer close(blockFinished)
		_, err := f.db.Other.Exec(f.context, `UPDATE auth_member_access SET allowed=FALSE, revision=8 WHERE member_id=9007199254740993`)
		blockFinished <- err
	}()
	waitForBlocker(t, f, pid, "")

	// Verify the old revision remains visible while the revocation transaction waits.
	var revision int64
	if err := f.db.Other.QueryRow(f.context, `SELECT revision FROM auth_member_access WHERE member_id=9007199254740993`).Scan(&revision); err != nil || revision != 7 {
		t.Fatalf("revocation committed before Go released the lock: %d, %v", revision, err)
	}

	unblock()
	if err := receive(t, goFinished); err != nil {
		t.Fatal(err)
	}
	if err := receive(t, blockFinished); err != nil {
		t.Fatal(err)
	}
	if _, err := f.prepare(cmd, 7); !errors.Is(err, bookdelete.ErrAuthorityDenied) {
		t.Fatalf("new request bypassed the committed Member block: %v", err)
	}
}

func receive(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(6 * time.Second):
		t.Fatal("Book deletion worker did not finish")
		return nil
	}
}
