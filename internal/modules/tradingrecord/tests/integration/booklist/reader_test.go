package booklist_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func TestBookListVisibilityAndPagination(t *testing.T) {
	h := setup(t)
	h.addBook(t, 9007199254741001, parentID, "ACTIVE", metadata)
	h.addBook(t, 9007199254741002, parentID, "ARCHIVED", metadata)
	h.addBook(t, 9007199254741003, parentID, "ACTIVE", metadata.Add(time.Hour))
	h.addBook(t, 9007199254741004, parentID, "DELETION_PENDING", metadata)
	h.addBook(t, 9007199254741005, parentID, "DELETION_FAILED", metadata)
	h.addBook(t, 9007199254741006, parentID, "ACTIVE", metadata)
	h.exec(t, `INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,created_at,updated_at)
        VALUES(11,$1,'BINANCE','other parent','ACTIVE',$2,$2)`, owner, metadata)
	h.addBook(t, 9007199254741007, 11, "ACTIVE", metadata)
	h.exec(t, `INSERT INTO trading_deleted_resources VALUES
        ($1,'TRADING_BOOK',9007199254741006,1),
        ($2,'TRADING_BOOK',9007199254741001,2),
        ($1,'TRADING_ACCOUNT',9007199254741002,3)`, owner, owner+1)

	all := []string{"9007199254741003", "9223372036854775807", "9007199254741002", "9007199254741001"}
	cases := []struct {
		name string
		page int64
		size int32
		want []string
	}{
		{"first", 0, 2, all[:2]},
		{"last", 1, 3, all[3:]},
		{"all", 0, 100, all},
		{"out of range", 2, 2, []string{}},
		{"maximum offset", math.MaxInt64, 1, []string{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := h.lister(t)(h.ctx, request(tc.page, tc.size))
			if err != nil || result.Items == nil || result.Total != 4 || result.Page != tc.page ||
				result.Size != tc.size || !reflect.DeepEqual(ids(result), tc.want) {
				t.Fatal(result, err)
			}
		})
	}
}

func TestBookListParentGuardsEvenForEmptyOrFarPages(t *testing.T) {
	cases := []struct {
		mode string
		want error
	}{
		{"empty", nil}, {"foreign", query.ErrNotFound}, {"absent", query.ErrNotFound},
		{"pending", query.ErrDeleted}, {"failed", query.ErrDeleted}, {"tombstone", query.ErrDeleted},
		{"purged proof", query.ErrDeleted}, {"invalid generation", query.ErrUnavailable},
	}

	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			h := setup(t)
			h.exec(t, "DELETE FROM trading_books WHERE owner_member_id=$1", owner)
			req := request(math.MaxInt64, 1)

			switch tc.mode {
			case "foreign":
				req.AccountID = "202"
			case "absent":
				req.AccountID = "999"
			case "pending":
				h.exec(t, "UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=$1", parentID)
			case "failed":
				h.exec(t, "UPDATE trading_accounts SET status='DELETION_FAILED',deletion_generation=1 WHERE id=$1", parentID)
			case "tombstone", "purged proof":
				h.exec(t, "INSERT INTO trading_deleted_resources VALUES($1,'TRADING_ACCOUNT',$2,1)", owner, parentID)
				if tc.mode == "purged proof" {
					h.exec(t, "DELETE FROM trading_accounts WHERE id=$1", parentID)
				}
			case "invalid generation":
				h.exec(t, "UPDATE trading_accounts SET status='ARCHIVED',deletion_generation=1 WHERE id=$1", parentID)
			}

			result, err := h.lister(t)(h.ctx, req)
			if !errors.Is(err, tc.want) {
				t.Fatal(result, err)
			}
			if tc.want == nil {
				if result.Items == nil || len(result.Items) != 0 || result.Total != 0 {
					t.Fatal(result)
				}
			} else if !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal("Guard returned payload", result)
			}
		})
	}
}

func TestBookListAuthorityScopeAndIsolation(t *testing.T) {
	h := setup(t)
	calls := 0
	execute, err := h.module.NewBookLister(h.runner, tradingrecord.BookListOptions{
		AuthorizeOwner: func(ctx context.Context, id string) error {
			calls++
			return allowFixtureOwner(ctx, id)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, err := execute(h.ctx, request(0, 20)); err != nil {
			t.Fatal(err)
		}
	}

	if calls != 2 {
		t.Fatal("authority not checked each time")
	}

	if _, err := h.module.NewBookLister(h.runner, tradingrecord.BookListOptions{}); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal("default allow", err)
	}

	if _, err := h.module.NewBookLister(nil, tradingrecord.BookListOptions{AuthorizeOwner: allowFixtureOwner}); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal(err)
	}

	var absent *tradingrecord.Module
	if _, err := absent.NewBookLister(h.runner, tradingrecord.BookListOptions{AuthorizeOwner: allowFixtureOwner}); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal(err)
	}

	read := func(r *adapter.Reader) error {
		_, err := r.ListBooks(h.ctx, account.OwnerID(owner), account.ID(parentID), 0, 20)
		return err
	}
	if err := read(adapter.New(h.pool, nil)); !errors.Is(err, database.ErrNoTx) {
		t.Fatal(err)
	}

	var saved *database.Scope
	err = h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		saved = scope
		if err := read(adapter.New(h.other, scope)); !errors.Is(err, database.ErrForeignPool) {
			t.Fatal(err)
		}

		_, err := execute(ctx, request(0, 20))
		if !errors.Is(err, database.ErrNested) {
			t.Fatal(err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := read(adapter.New(h.pool, saved)); !errors.Is(err, database.ErrClosed) {
		t.Fatal(err)
	}

	for _, isolation := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		runner, _ := database.NewRunner(h.pool, database.Options{
			Isolation:      isolation,
			CleanupTimeout: time.Second,
			ObserveCleanup: func(error) {},
		})
		err := runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error { return read(adapter.New(h.pool, scope)) })
		if !errors.Is(err, query.ErrUnavailable) {
			t.Fatal("unsupported isolation", err)
		}
	}
}

func TestBookListRejectsDamageAndCommitFailure(t *testing.T) {
	for _, mode := range []string{"generation", "empty zone", "infinity", "commit"} {
		t.Run(mode, func(t *testing.T) {
			h := setup(t)
			service := h.service(t, nil)

			switch mode {
			case "generation":
				h.exec(t, "UPDATE trading_books SET deletion_generation=1 WHERE id=$1", bookID)
			case "empty zone":
				h.exec(t, "UPDATE trading_books SET review_timezone='' WHERE id=$1", bookID)
			case "infinity":
				h.exec(t, "UPDATE trading_books SET created_at='infinity' WHERE id=$1", bookID)
			case "commit":
				service = h.service(t, func(ctx context.Context, scope *database.Scope) error {
					_, err := scope.Exec(ctx, h.pool, "INSERT INTO deferred_checks VALUES('book-list-check','missing')")
					return err
				})
			}

			result, err := service.Execute(h.ctx, request(0, 20))
			if err == nil || !reflect.DeepEqual(result, query.BookPage{}) {
				t.Fatal("partial result", result, err)
			}

			if h.pool.Stat().AcquiredConns() != 0 {
				t.Fatal("rows leaked")
			}

			var count int
			if err := h.pool.QueryRow(h.ctx, "SELECT count(*) FROM deferred_checks").Scan(&count); err != nil ||
				count != 0 {
				t.Fatal("rollback failed", err)
			}
		})
	}
}

func TestBookListDoesNotWaitForRowWriter(t *testing.T) {
	h := setup(t)
	tx, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())

	if _, err = tx.Exec(h.ctx, "UPDATE trading_accounts SET status='ARCHIVED' WHERE id=$1", parentID); err != nil {
		t.Fatal(err)
	}

	if _, err = tx.Exec(h.ctx, "UPDATE trading_books SET display_name='uncommitted' WHERE id=$1", bookID); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
	defer cancel()

	result, err := h.lister(t)(ctx, request(0, 20))
	if err != nil || len(result.Items) != 1 || result.Items[0].DisplayName != "owner book" {
		t.Fatal(result, err)
	}
}
