package booklist_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

type harness struct {
	ctx         context.Context
	pool, other *pgxpool.Pool
	runner      *database.Runner
	module      *tradingrecord.Module
}

const owner int64 = 9007199254740993

const parentID int64 = 9223372036854775806

const bookID int64 = 9223372036854775807

var metadata = time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)

func setup(t *testing.T) *harness {
	t.Helper()
	db := accountbook.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: time.Second,
		ObserveCleanup: func(error) { t.Error("cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}

	module, err := tradingrecord.New(db.Pool)
	if err != nil {
		t.Fatal(err)
	}

	h := &harness{
		ctx:    ctx,
		pool:   db.Pool,
		other:  db.Other,
		runner: runner,
		module: module,
	}
	h.exec(t, "UPDATE trading_accounts SET created_at=$1,updated_at=$1", metadata)
	h.exec(t, "UPDATE trading_books SET created_at=$1,updated_at=$1", metadata)
	return h
}

func (h *harness) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := h.pool.Exec(h.ctx, sql, args...); err != nil {
		t.Fatal("fixture SQL failed", err)
	}
}

func (h *harness) addBook(t *testing.T, id, parent int64, status string, at time.Time) {
	t.Helper()
	generation := int64(0)
	if status == "DELETION_PENDING" || status == "DELETION_FAILED" {
		generation = 1
	}

	h.exec(t, `INSERT INTO trading_books (
        id,account_id,owner_member_id,venue,display_name,product_family,position_mode,
        settlement_asset,review_timezone,status,deletion_generation,created_at,updated_at
    ) VALUES ($1,$2,$3,'BINANCE','원문 book','LINEAR_PERPETUAL','ONE_WAY','USDT','Asia/Seoul',$4,$5,$6,$6)`,
		id, parent, owner, status, generation, at)
}

func allowFixtureOwner(_ context.Context, id string) error {
	// Explicit synthetic authority stub; no Member authentication is implemented here.
	if id != strconv.FormatInt(owner, 10) {
		return query.ErrNotFound
	}

	return nil
}

func request(page int64, size int32) query.ListBooksQuery {
	return query.ListBooksQuery{
		OwnerID:   strconv.FormatInt(owner, 10),
		AccountID: strconv.FormatInt(parentID, 10),
		Page:      page,
		Size:      size,
	}
}

func (h *harness) lister(t *testing.T) func(context.Context, query.ListBooksQuery) (query.BookPage, error) {
	t.Helper()
	execute, err := h.module.NewBookLister(h.runner, tradingrecord.BookListOptions{AuthorizeOwner: allowFixtureOwner})
	if err != nil {
		t.Fatal(err)
	}

	return execute
}

func (h *harness) get(t *testing.T, id string) (query.Book, error) {
	t.Helper()
	var result query.Book

	err := h.runner.Run(h.ctx, func(ctx context.Context, scope *database.Scope) error {
		var err error
		result, err = h.module.Bind(scope).Book(ctx, query.Request{OwnerID: strconv.FormatInt(owner, 10), ResourceID: id})
		return err
	})
	if err != nil {
		return query.Book{}, err
	}

	return result, nil
}

func (h *harness) service(t *testing.T, before func(context.Context, *database.Scope) error) *app.BookListService {
	t.Helper()
	s, err := app.NewBookList(
		func(ctx context.Context, fn func(context.Context, persistence.BookListReader) error) error {
			return h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
				if before != nil {
					if err := before(ctx, scope); err != nil {
						return err
					}
				}

				return fn(ctx, adapter.New(h.pool, scope))
			})
		},
		func(ctx context.Context, id account.OwnerID) error {
			return allowFixtureOwner(ctx, strconv.FormatInt(int64(id), 10))
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func ids(page query.BookPage) []string {
	result := make([]string, 0, len(page.Items))

	for _, item := range page.Items {
		result = append(result, item.ID)
	}

	return result
}
