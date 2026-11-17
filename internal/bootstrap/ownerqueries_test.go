package bootstrap_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	fixture "github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const owner = "9007199254740993"

const accountID = "9223372036854775806"

const bookID = "9223372036854775807"

func setup(t *testing.T) (postgres.Database, *database.Runner, ownerquery.Queries) {
	t.Helper()
	db := fixture.Open(t)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}

	queries, err := bootstrap.NewOwnerQueries(db.Pool, runner)
	if err != nil {
		t.Fatal(err)
	}

	return db, runner, queries
}

func TestOwnerQueriesPreserveBigintIDsAndHideForeignResources(t *testing.T) {
	_, _, q := setup(t)
	ctx := context.Background()
	a, err := q.Account(ctx, ownerquery.Request{OwnerID: owner, ResourceID: accountID})
	if err != nil || a.ID != accountID || a.DisplayName != "owner account" {
		t.Fatalf("owner account query: %v", err)
	}

	b, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID})
	if err != nil || b.ID != bookID || b.AccountID != accountID || b.ReviewTimezone != "UTC" {
		t.Fatalf("owner book query: %v", err)
	}

	for _, id := range []string{"302", "123456"} {
		view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: id})
		if !errors.Is(err, ownerquery.ErrNotFound) || view.ID != "" || view.DisplayName != "" {
			t.Fatal("foreign/absent book distinction or payload")
		}
	}

	for _, id := range []string{"202", "123456"} {
		view, err := q.Account(ctx, ownerquery.Request{OwnerID: owner, ResourceID: id})
		if !errors.Is(err, ownerquery.ErrNotFound) || view.ID != "" {
			t.Fatal("foreign/absent account distinction or payload")
		}
	}
}

func TestDeletionCommitBlocksFreshQueriesWithoutLockingOrdinaryReads(t *testing.T) {
	db, _, q := setup(t)
	ctx := context.Background()
	tx, err := db.Other.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	if _, err = tx.Exec(ctx, `SELECT id FROM trading_accounts WHERE id=9223372036854775806 FOR UPDATE;
SELECT id FROM trading_books WHERE id=9223372036854775807 FOR UPDATE;
UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806;
UPDATE trading_books SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775807`); err != nil {
		t.Fatal(err)
	}

	readctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	if _, err = q.Book(readctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); err != nil {
		t.Fatalf("ordinary snapshot unexpectedly waited on writer: %v", err)
	}

	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); !errors.Is(err, ownerquery.ErrDeleted) ||
		view.ID != "" {
		t.Fatal("fresh book query ignored deletion commit")
	}

	if view, err := q.Account(ctx, ownerquery.Request{OwnerID: owner, ResourceID: accountID}); !errors.Is(err, ownerquery.ErrDeleted) ||
		view.ID != "" {
		t.Fatal("fresh account query ignored deletion commit")
	}
}

func TestOwnedTombstonesSurvivePurgeAndStayHiddenFromOtherOwners(t *testing.T) {
	db, _, q := setup(t)
	ctx := context.Background()
	_, err := db.Pool.Exec(ctx, `INSERT INTO trading_deleted_resources VALUES
(9007199254740993,'TRADING_ACCOUNT',9223372036854775806,1),(9007199254740993,'TRADING_BOOK',9223372036854775807,1);
DELETE FROM trading_books WHERE id=9223372036854775807;DELETE FROM trading_accounts WHERE id=9223372036854775806`)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = q.Account(ctx, ownerquery.Request{OwnerID: owner, ResourceID: accountID}); !errors.Is(err, ownerquery.ErrDeleted) {
		t.Fatal("account tombstone lost")
	}

	if _, err = q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); !errors.Is(err, ownerquery.ErrDeleted) {
		t.Fatal("book tombstone lost")
	}

	if _, err = q.Book(ctx, ownerquery.Request{OwnerID: "9007199254740994", ResourceID: bookID}); !errors.Is(err, ownerquery.ErrNotFound) {
		t.Fatal("foreign tombstone leaked")
	}
}

func TestParentGuardAndArchivedPolicy(t *testing.T) {
	db, _, q := setup(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `UPDATE trading_accounts SET status='ARCHIVED' WHERE id=9223372036854775806`); err != nil {
		t.Fatal(err)
	}

	if _, err := q.Account(ctx, ownerquery.Request{OwnerID: owner, ResourceID: accountID}); err != nil {
		t.Fatal("archived account unexpectedly hidden")
	}

	if view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); err != nil ||
		view.ID != bookID {
		t.Fatal("approved archived-parent metadata hidden", err)
	}

	if _, err := db.Pool.Exec(ctx, `UPDATE trading_books SET status='ARCHIVED' WHERE id=9223372036854775807`); err != nil {
		t.Fatal(err)
	}

	if view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); err != nil ||
		view.Status != "ARCHIVED" {
		t.Fatal("approved archived metadata hidden", err)
	}

	if _, err := db.Pool.Exec(ctx, `UPDATE trading_accounts SET status='DELETION_FAILED',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
		t.Fatal(err)
	}

	if view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); !errors.Is(err, ownerquery.ErrDeleted) ||
		view.ID != "" {
		t.Fatal("active book ignored parent deletion")
	}
}

func TestBoundQueriesRejectMissingExpiredAndForeignTransaction(t *testing.T) {
	db, runner, _ := setup(t)
	ctx := context.Background()
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}

	request := ownerquery.Request{OwnerID: owner, ResourceID: accountID}
	if _, err = module.Bind(nil).Account(ctx, request); !errors.Is(err, ownerquery.ErrUnavailable) {
		t.Fatal("missing Tx fell back to pool")
	}

	var escaped ownerquery.Queries
	if err = runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		escaped = module.Bind(scope)
		_, err := escaped.Account(ctx, request)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if _, err = escaped.Account(ctx, request); !errors.Is(err, ownerquery.ErrUnavailable) {
		t.Fatal("expired capability stayed usable")
	}

	foreign, err := tradingrecord.New(db.Other)
	if err != nil {
		t.Fatal(err)
	}

	if err = runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		_, err := foreign.Bind(scope).Account(ctx, request)
		return err
	}); !errors.Is(err, ownerquery.ErrUnavailable) {
		t.Fatal("foreign pool accepted")
	}
}

func TestOwnerQueryFailureDoesNotExposeDriverDetails(t *testing.T) {
	db, _, q := setup(t)
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `DROP TABLE trading_deleted_resources`); err != nil {
		t.Fatal(err)
	}

	view, err := q.Book(ctx, ownerquery.Request{OwnerID: owner, ResourceID: bookID})
	if !errors.Is(err, ownerquery.ErrUnavailable) ||
		view.ID != "" ||
		strings.Contains(err.Error(), "trading_deleted_resources") {
		t.Fatal("driver detail or partial payload exposed")
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if view, err = q.Book(canceled, ownerquery.Request{OwnerID: owner, ResourceID: bookID}); !errors.Is(err, context.Canceled) ||
		view.ID != "" {
		t.Fatal("canceled query returned a payload")
	}
}

func TestBoundQueriesRecheckCurrentGuardWithinSameTransaction(t *testing.T) {
	db, runner, _ := setup(t)
	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}

	request := ownerquery.Request{OwnerID: owner, ResourceID: bookID}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
		queries := module.Bind(scope)
		if _, err := queries.Book(ctx, request); err != nil {
			return err
		}

		if _, err := db.Other.Exec(ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
			return err
		}

		view, err := queries.Book(ctx, request)
		if view.ID != "" {
			t.Error("stale read payload reused after deletion commit")
		}

		return err
	})
	if !errors.Is(err, ownerquery.ErrDeleted) {
		t.Fatalf("current Guard was not rechecked: %v", err)
	}
}

func TestOwnerQueriesRejectTransactionSnapshotsThatCanStayStale(t *testing.T) {
	db, _, _ := setup(t)

	for _, level := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		t.Run(string(level), func(t *testing.T) {
			runner, err := database.NewRunner(db.Pool, database.Options{
				CleanupTimeout: time.Second,
				ObserveCleanup: func(error) {},
				Isolation:      level,
			})
			if err != nil {
				t.Fatal(err)
			}

			queries, err := bootstrap.NewOwnerQueries(db.Pool, runner)
			if err != nil {
				t.Fatal(err)
			}

			view, err := queries.Book(context.Background(), ownerquery.Request{OwnerID: owner, ResourceID: bookID})
			if !errors.Is(err, ownerquery.ErrUnavailable) || view.ID != "" {
				t.Fatal("non-READ-COMMITTED query profile accepted")
			}
		})
	}
}
