package accountcreate_test

import (
	"context"
	_ "embed"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	adapter "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/outbound/postgres/account"
	app "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

//go:embed testdata/member-authority-account-create-candidate.sql
var authorityFenceSQL string

const owner int64 = 9007199254740993

var metadata = time.Date(2026, 11, 16, 1, 2, 3, 456789000, time.UTC)

func request() command.Command {
	return command.Command{
		OwnerID:     "9007199254740993",
		Venue:       "BINANCE",
		DisplayName: "한글 account",
		Key:         "request-1",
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
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	t.Cleanup(cancel)
	accountbook.InstallAccountControls(t, ctx, db.Pool, "../../../../../../migrations/tradingrecord/0003_account_controls.sql")
	// Existing V1 relation shape, only inside the test-owned schema; Member rows are fixture stubs.
	if _, err := db.Pool.Exec(ctx, `CREATE TABLE trading_idempotency(
owner_member_id bigint NOT NULL REFERENCES members(id),operation_id varchar(80) NOT NULL,
request_key varchar(128) NOT NULL,payload_fingerprint char(64) NOT NULL,resource_id bigint,
created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,PRIMARY KEY(owner_member_id,operation_id,request_key));
CREATE TABLE trading_review_snowflake_nodes(node_id smallint PRIMARY KEY CHECK(node_id BETWEEN 0 AND 1023),
last_millisecond bigint NOT NULL CHECK(last_millisecond BETWEEN -1 AND 2199023255551),sequence integer NOT NULL CHECK(sequence BETWEEN 0 AND 4095),
CHECK(last_millisecond>=0 OR sequence=0));
-- Test-only explicit provisioning, never performed by a generator helper.
INSERT INTO trading_review_snowflake_nodes VALUES(23,-1,0);`); err != nil {
		t.Fatal("creation fixture setup failed")
	}

	// The fixture pins the Auth-owned candidate independently of a Core checkout.
	if _, err := db.Pool.Exec(ctx, `CREATE TABLE auth_member_access(
member_id bigint PRIMARY KEY REFERENCES members(id) ON DELETE RESTRICT,
allowed boolean NOT NULL DEFAULT FALSE, revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0));
INSERT INTO auth_member_access(member_id, allowed) VALUES(9007199254740993, true), (9007199254740994, true);
`+authorityFenceSQL); err != nil {
		t.Fatal("authority fixture setup failed", err)
	}

	r, err := database.NewRunner(db.Pool, database.Options{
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
		runner: r,
	}
	h.ids.Store(1000)
	return h
}

type hookedStore struct {
	persistence.AccountCreationStore
	hook func(string) error
}

func (s hookedStore) LockOwnerAuthority(ctx context.Context, owner account.OwnerID, revision int64) error {
	if err := s.hook("before authority"); err != nil {
		return err
	}

	return s.AccountCreationStore.LockOwnerAuthority(ctx, owner, revision)
}

func (s hookedStore) Claim(ctx context.Context, o account.OwnerID, key, fp string) (persistence.AccountCreationClaim, error) {
	if err := s.hook("before claim"); err != nil {
		return persistence.AccountCreationClaim{}, err
	}

	c, err := s.AccountCreationStore.Claim(ctx, o, key, fp)
	if err == nil && c.New {
		err = s.hook("claim")
	}

	return c, err
}

func (s hookedStore) Insert(ctx context.Context, a *account.Account) (*account.Account, error) {
	saved, err := s.AccountCreationStore.Insert(ctx, a)
	if err == nil {
		err = s.hook("insert")
	}

	return saved, err
}

func (s hookedStore) Complete(ctx context.Context, o account.OwnerID, key string, id account.ID) error {
	if err := s.hook("before complete"); err != nil {
		return err
	}

	if err := s.AccountCreationStore.Complete(ctx, o, key, id); err != nil {
		return err
	}

	return s.hook("complete")
}

func (s hookedStore) LoadByID(ctx context.Context, o account.OwnerID, id account.ID) (*account.Account, error) {
	if err := s.hook("before load"); err != nil {
		return nil, err
	}

	return s.AccountCreationStore.LoadByID(ctx, o, id)
}

func (h *harness) service(t *testing.T, hook func(context.Context, *database.Scope, string) error) *app.Service {
	t.Helper()
	tx := func(ctx context.Context, fn func(context.Context, persistence.AccountCreationStore) error) error {
		return h.runner.Run(ctx, func(ctx context.Context, scope *database.Scope) error {
			var store persistence.AccountCreationStore = adapter.New(h.pool, scope)
			if hook != nil {
				store = hookedStore{store, func(event string) error { return hook(ctx, scope, event) }}
			}

			return fn(ctx, store)
		})
	}
	s, err := app.New(tx, func(context.Context) (account.ID, error) { return account.ID(h.ids.Add(1)), nil },
		func() time.Time { return metadata }, func(context.Context, account.OwnerID) (int64, error) { return 1, nil }) // Test receipt, real SQL fence.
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

func (h *harness) assertEmpty(t *testing.T) {
	t.Helper()
	if h.count(t, "SELECT count(*) FROM trading_accounts") != 2 ||
		h.count(t, "SELECT count(*) FROM trading_account_controls") != 2 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency") != 0 {
		t.Fatal("creation, control, or mapping survived rollback")
	}
}

func TestAccountCreationModuleWithDurableSnowflake(t *testing.T) {
	h := setup(t)
	generator, err := identity.NewSnowflake(h.pool, h.runner, 23, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	m, err := record.New(h.pool)
	if err != nil {
		t.Fatal(err)
	}

	checks, allocations := 0, 0
	options := record.AccountCreationOptions{
		NextID: func(ctx context.Context) (int64, error) {
			allocations++
			return generator.Next(ctx)
		},
		Now: func() time.Time { return metadata.Add(789 * time.Nanosecond) },
		AuthorizeOwner: func(_ context.Context, id string) (int64, error) {
			checks++
			if id != request().OwnerID {
				return 0, errors.New("unexpected fixture owner")
			}

			return 1, nil
		},
	}
	create, err := m.NewAccountCreator(h.runner, options)
	if err != nil {
		t.Fatal(err)
	}

	created, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	replay, err := create(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}

	if created != replay ||
		allocations != 1 ||
		checks != 2 ||
		created.Status != "ACTIVE" ||
		created.DisplayName != request().DisplayName {
		t.Fatalf("module replay mismatch %+v %+v", created, replay)
	}

	var stored time.Time
	if err := h.pool.QueryRow(h.ctx, "SELECT created_at FROM trading_accounts WHERE id::text=$1", created.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}

	if !created.CreatedAt.Equal(stored) || created.CreatedAt.Nanosecond()%1000 != 0 {
		t.Fatal("Result does not use stored metadata")
	}

	if h.count(t, "SELECT count(*) FROM trading_accounts") != 3 ||
		h.count(t, "SELECT count(*) FROM trading_idempotency WHERE resource_id IS NOT NULL") != 1 ||
		h.count(t, "SELECT count(*) FROM trading_books") != 2 ||
		h.count(t, "SELECT count(*) FROM trading_review_snowflake_nodes") != 1 {
		t.Fatal("unexpected persisted effects")
	}

	denied := errors.New("fixture current authority denied")
	options.AuthorizeOwner = func(context.Context, string) (int64, error) { return 0, denied }
	blocked, _ := m.NewAccountCreator(h.runner, options)
	if r, err := blocked(h.ctx, request()); !errors.Is(err, denied) ||
		r != (command.Result{}) ||
		allocations != 1 {
		t.Fatal("authority bypassed on replay")
	}

	options.AuthorizeOwner = nil
	if _, err := m.NewAccountCreator(h.runner, options); !errors.Is(err, command.ErrUnavailable) {
		t.Fatal("missing authority accepted")
	}
}
