package bookcreate_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/book"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

const owner int64 = 9007199254740993

const parentID int64 = 9007199254740993

var metadata = time.Date(2026, 1, 1, 0, 0, 0, 456789000, time.UTC)

func request() command.Command {
	return command.Command{
		OwnerID:         "9007199254740993",
		AccountID:       "9007199254740993",
		DisplayName:     "한글 book",
		ProductFamily:   "LINEAR_PERPETUAL",
		PositionMode:    "ONE_WAY",
		SettlementAsset: "USDT",
		ReviewTimezone:  "Asia/Seoul",
		Key:             "request-1",
	}
}

type harness struct {
	ctx         context.Context
	pool, other *pgxpool.Pool
	runner      *database.Runner
	ids         atomic.Int64
}

func setup(t *testing.T) *harness {
	t.Helper()
	db := accountbook.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	if _, err := db.Pool.Exec(ctx, `CREATE TABLE trading_idempotency(owner_member_id bigint NOT NULL REFERENCES members(id),operation_id varchar(80) NOT NULL,
request_key varchar(128) NOT NULL,payload_fingerprint char(64) NOT NULL,resource_id bigint,created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
PRIMARY KEY(owner_member_id,operation_id,request_key));
CREATE TABLE trading_review_snowflake_nodes(node_id smallint PRIMARY KEY CHECK(node_id BETWEEN 0 AND 1023),last_millisecond bigint NOT NULL CHECK(last_millisecond BETWEEN -1 AND 2199023255551),
sequence integer NOT NULL CHECK(sequence BETWEEN 0 AND 4095),CHECK(last_millisecond>=0 OR sequence=0));
-- Test-only explicit provisioning, never performed by a generator helper.
INSERT INTO trading_review_snowflake_nodes VALUES(24,-1,0);
INSERT INTO trading_accounts(id,owner_member_id,venue,display_name,status,created_at,updated_at)
VALUES(9007199254740993,9007199254740993,'BINANCE','fixture parent','ACTIVE','2026-01-02T00:00:00Z','2026-01-02T00:00:00Z');`); err != nil {
		t.Fatal("Book fixture setup failed")
	}

	accountbook.InstallAccountControls(t, ctx, db.Pool, "../../../../../../migrations/tradingrecord/0003_account_controls.sql")
	accountbook.InstallBookCreationAuthority(t, ctx, db.Pool)

	runner, err := database.NewRunner(db.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("cleanup failed; details suppressed") },
	})
	if err != nil {
		t.Fatal(err)
	}

	h := &harness{
		ctx:    ctx,
		pool:   db.Pool,
		other:  db.Other,
		runner: runner,
	}
	h.ids.Store(1000)
	return h
}

type hookedStore struct {
	persistence.BookCreationStore
	hook func(string) error
}

func (s hookedStore) LockOwnerAuthority(ctx context.Context, owner account.OwnerID, revision int64) error {
	if err := s.hook("before authority"); err != nil {
		return err
	}
	return s.BookCreationStore.LockOwnerAuthority(ctx, owner, revision)
}

func (s hookedStore) LoadReplayByID(ctx context.Context, owner account.OwnerID, id book.ID) (book.Snapshot, error) {
	if err := s.hook("before replay"); err != nil {
		return book.Snapshot{}, err
	}
	return s.BookCreationStore.LoadReplayByID(ctx, owner, id)
}

func (s hookedStore) Claim(ctx context.Context, o account.OwnerID, key, fp string) (persistence.BookCreationClaim, error) {
	if err := s.hook("before claim"); err != nil {
		return persistence.BookCreationClaim{}, err
	}

	claim, err := s.BookCreationStore.Claim(ctx, o, key, fp)
	if err == nil && claim.New {
		err = s.hook("claim")
	}

	return claim, err
}

func (s hookedStore) LoadParentByID(ctx context.Context, o account.OwnerID, id account.ID) (*account.Account, error) {
	if err := s.hook("before parent"); err != nil {
		return nil, err
	}

	p, err := s.BookCreationStore.LoadParentByID(ctx, o, id)
	if err == nil {
		err = s.hook("parent")
	}

	return p, err
}

func (s hookedStore) Insert(ctx context.Context, b *book.Book) (*book.Book, error) {
	saved, err := s.BookCreationStore.Insert(ctx, b)
	if err == nil {
		err = s.hook("insert")
	}

	return saved, err
}

func (s hookedStore) Complete(ctx context.Context, o account.OwnerID, key string, id book.ID) error {
	if err := s.hook("before complete"); err != nil {
		return err
	}

	if err := s.BookCreationStore.Complete(ctx, o, key, id); err != nil {
		return err
	}

	return s.hook("complete")
}

func (h *harness) service(t *testing.T, hook func(context.Context, *database.Scope, string) error) *app.Service {
	t.Helper()
	tx := func(ctx context.Context, fn func(context.Context, persistence.BookCreationStore) error) error {
		return h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var store persistence.BookCreationStore = adapter.New(h.pool, scope)
			if hook != nil {
				store = hookedStore{store, func(event string) error { return hook(ctx, scope, event) }}
			}

			return fn(ctx, store)
		})
	}
	s, err := app.New(
		tx,
		func(context.Context) (book.ID, error) { return book.ID(h.ids.Add(1)), nil },
		func() time.Time { return metadata },
		func(context.Context, account.OwnerID) (int64, error) { return 1, nil },
	) // The receipt is synthetic. The lock uses the actual transaction and fixture SQL.
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func (h *harness) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := h.pool.Exec(h.ctx, query, args...); err != nil {
		t.Fatal("fixture mutation failed")
	}
}

func (h *harness) count(t *testing.T, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.pool.QueryRow(h.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal("fixture count failed")
	}

	return n
}

func (h *harness) unchanged(t *testing.T) {
	t.Helper()
	if h.count(t, "SELECT count(*) FROM trading_books") != 2 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency") != 0 ||
		h.count(t, "SELECT count(*) FROM trading_accounts") != 3 {
		t.Fatal("Book or claim survived rejected creation")
	}
}
