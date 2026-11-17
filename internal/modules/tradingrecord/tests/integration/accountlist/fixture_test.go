package accountlist_test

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
}

const owner int64 = 9007199254740993

var storedTime = time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)

func setup(t *testing.T) *harness {
	t.Helper()
	db := accountbook.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) { t.Error("cleanup failed") }})
	if err != nil {
		t.Fatal(err)
	}

	h := &harness{
		ctx:    ctx,
		pool:   db.Pool,
		other:  db.Other,
		runner: runner,
	}
	// Use the existing fixture rows and preserve Book FKs; this changes test data only.
	h.exec(t, "UPDATE trading_accounts SET created_at=$1,updated_at=$1", storedTime)
	return h
}

func (h *harness) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := h.pool.Exec(h.ctx, sql, args...); err != nil {
		t.Fatal("fixture SQL failed", err)
	}
}

func (h *harness) add(t *testing.T, id int64, status string, at time.Time) {
	t.Helper()
	generation := int64(0)
	if status == "DELETION_PENDING" || status == "DELETION_FAILED" {
		generation = 1
	}

	h.exec(
		t,
		`INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,deletion_generation,created_at,updated_at)
VALUES($1,$2,'BINANCE','원문 account',$3,$4,$5,$5)`,
		id,
		owner,
		status,
		generation,
		at,
	)
}

func (h *harness) module(t *testing.T, authorize func(context.Context, string) error) func(context.Context, query.ListAccountsQuery) (query.AccountPage, error) {
	t.Helper()
	m, err := tradingrecord.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	execute, err := m.NewAccountLister(h.runner, tradingrecord.AccountListOptions{AuthorizeOwner: authorize})
	if err != nil {
		t.Fatal(err)
	}

	return execute
}

func allowFixtureOwner(_ context.Context, id string) error {
	// Explicit synthetic authority stub, not Member authentication/authority.
	if id != strconv.FormatInt(owner, 10) {
		return query.ErrNotFound
	}

	return nil
}

func request(page int64, size int32) query.ListAccountsQuery {
	return query.ListAccountsQuery{
		OwnerID: strconv.FormatInt(owner, 10),
		Page:    page,
		Size:    size,
	}
}

func (h *harness) service(t *testing.T, before func(context.Context, *database.Scope) error) *app.AccountListService {
	t.Helper()
	s, err := app.NewAccountList(func(ctx context.Context, fn func(context.Context, persistence.AccountListReader) error) error {
		return h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			if before != nil {
				if err := before(ctx, scope); err != nil {
					return err
				}
			}

			return fn(ctx, adapter.New(h.pool, scope))
		})
	}, func(ctx context.Context, id account.OwnerID) error {
		return allowFixtureOwner(ctx, strconv.FormatInt(int64(id), 10))
	})
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func ids(page query.AccountPage) []string {
	result := make([]string, 0, len(page.Items))

	for _, item := range page.Items {
		result = append(result, item.ID)
	}

	return result
}
