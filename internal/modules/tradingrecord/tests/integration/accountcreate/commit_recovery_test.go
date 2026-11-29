package accountcreate_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

type queryStart func(*pgx.Conn, pgx.TraceQueryStartData)

func (trace queryStart) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	trace(conn, data)
	return ctx
}

func (queryStart) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (h *harness) accountCreator(t *testing.T, pool *pgxpool.Pool) func(context.Context, command.Command) (command.Result, error) {
	t.Helper()
	runner, err := database.NewRunner(pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("account recovery fixture cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := record.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	create, err := module.NewAccountCreator(runner, record.AccountCreationOptions{
		NextID:         func(context.Context) (int64, error) { return h.ids.Add(1), nil },
		Now:            func() time.Time { return metadata },
		AuthorizeOwner: func(context.Context, string) (int64, error) { return 1, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return create
}

type failedCommit struct {
	conn       *postgres.CommitFaultConn
	backendPID int32
}

func (h *harness) loseAccountCommit(t *testing.T, mode int32) failedCommit {
	t.Helper()
	var wire *postgres.CommitWire
	var failure failedCommit
	cfg := h.pool.Config()
	cfg.ConnConfig.Tracer = queryStart(func(conn *pgx.Conn, data pgx.TraceQueryStartData) {
		// Snowflake is supplied by a fixture function. In this pool the first
		// COMMIT after allocation is the actual Account/receipt transaction.
		if data.SQL == "commit" && h.ids.Load() == 1001 && failure.conn == nil {
			failure.backendPID = int32(conn.PgConn().PID())
			failure.conn = wire.Arm(mode, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, cfg)

	result, err := h.accountCreator(t, wire.Pool)(h.ctx, request())
	if result != (command.Result{}) || !errors.Is(err, command.ErrOutcomeUnknown) ||
		!errors.Is(err, database.ErrCommitUnknown) || failure.conn == nil || !failure.conn.Triggered() {
		t.Fatalf("failed COMMIT did not produce an unknown outcome and an empty result: %+v %v", result, err)
	}
	if h.ids.Load() != 1001 || failure.conn.Sent() != (mode != postgres.CommitNotSent) {
		t.Fatal("requested transport boundary was not exercised exactly once")
	}
	return failure
}

func (h *harness) requireRecoveredAccount(t *testing.T, result command.Result, wantID string) {
	t.Helper()
	if result.ID != wantID || result.DisplayName != request().DisplayName ||
		result.Venue != "BINANCE" || result.Status != "ACTIVE" || !result.CreatedAt.Equal(metadata) {
		t.Fatalf("unexpected recovered account: %+v", result)
	}
	count := h.count(t, `SELECT count(*) FROM trading_idempotency i
JOIN trading_accounts a ON a.id=i.resource_id AND a.owner_member_id=i.owner_member_id
WHERE i.owner_member_id=$1 AND i.operation_id='createTradingAccount' AND i.request_key=$2 AND a.id::text=$3`,
		owner, request().Key, wantID)
	if count != 1 || h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 ||
		h.count(t, "SELECT count(*) FROM trading_accounts") != 3 {
		t.Fatal("same-key recovery did not leave exactly one new Account and one completed mapping")
	}
}

func TestCreateAccountCommitResponseLostReplaysOriginalID(t *testing.T) {
	h := setup(t)
	failure := h.loseAccountCommit(t, postgres.CommitResponseHidden)
	if failure.conn.Tag() != "COMMIT" {
		t.Fatal("the server did not confirm the original COMMIT")
	}

	retry := h.accountCreator(t, h.pool)
	recovered, err := retry(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	h.requireRecoveredAccount(t, recovered, "1001")
	if h.ids.Load() != 1001 {
		t.Fatal("committed replay allocated another Account ID")
	}

	changed := request()
	changed.DisplayName = "different fingerprint"
	if got, err := retry(h.ctx, changed); !errors.Is(err, command.ErrConflict) || got != (command.Result{}) {
		t.Fatalf("same key accepted a different fingerprint: %+v %v", got, err)
	}

	h.exec(t, setAllowed, false, owner, 1)
	if got, err := retry(h.ctx, request()); !errors.Is(err, command.ErrAuthorityDenied) || got != (command.Result{}) {
		t.Fatalf("same-key recovery bypassed current member authority: %+v %v", got, err)
	}
	h.requireRecoveredAccount(t, recovered, "1001")
}

func TestCreateAccountCommitNotSentCanCreateOnceWithSameKey(t *testing.T) {
	h := setup(t)
	h.loseAccountCommit(t, postgres.CommitNotSent)
	h.assertEmpty(t)

	retry := h.accountCreator(t, h.pool)
	recovered, err := retry(h.ctx, request())
	if err != nil {
		t.Fatal(err)
	}
	h.requireRecoveredAccount(t, recovered, "1002")
	if got, err := retry(h.ctx, request()); err != nil || got != recovered || h.ids.Load() != 1002 {
		t.Fatalf("subsequent retry did not reuse the completed mapping: %+v %v", got, err)
	}
}

// Commit gate for this test-owned schema. The advisory lock is never part of
// the Account recovery path. It lets PostgreSQL receive COMMIT but stay active.
const accountCommitGateDDL = `
CREATE FUNCTION wait_at_account_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(TG_TABLE_SCHEMA), NEW.id::integer);
    RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER wait_at_account_commit
AFTER INSERT ON trading_accounts DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION wait_at_account_commit();
`

func TestCreateAccountPendingCommitFencesSameKeyRetry(t *testing.T) {
	h := setup(t)
	h.exec(t, accountCommitGateDDL)
	barrier, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = barrier.Rollback(context.Background()) }()
	var barrierPID int32
	if err := barrier.QueryRow(h.ctx, "SELECT pg_backend_pid()").Scan(&barrierPID); err != nil {
		t.Fatal(err)
	}
	if _, err := barrier.Exec(h.ctx, "SELECT pg_advisory_xact_lock(hashtext(current_schema()), 1001)"); err != nil {
		t.Fatal(err)
	}

	failure := h.loseAccountCommit(t, postgres.CommitResponseDetached)
	blocked(t, h, barrierPID, failure.backendPID)
	h.assertEmpty(t)

	// Use a fresh connection and record the retry PID when it reaches the
	// unique-key INSERT. The initial SELECT has already returned a miss.
	claimPID := make(chan int32, 1)
	cfg := h.pool.Config()
	cfg.ConnConfig.Tracer = queryStart(func(conn *pgx.Conn, data pgx.TraceQueryStartData) {
		if strings.HasPrefix(data.SQL, "INSERT INTO trading_idempotency") {
			select {
			case claimPID <- int32(conn.PgConn().PID()):
			default:
			}
		}
	})
	retryPool, err := pgxpool.NewWithConfig(h.ctx, cfg)
	if err != nil {
		t.Fatal("retry pool unavailable")
	}
	defer retryPool.Close()
	retry := h.accountCreator(t, retryPool)
	ctx, cancel := context.WithCancel(h.ctx)
	result := launch(func() (command.Result, error) { return retry(ctx, request()) })
	defer func() {
		cancel()
		_ = barrier.Rollback(context.Background())
		joined(t, result)
	}()

	blocked(t, h, failure.backendPID, pid(t, claimPID))
	h.assertEmpty(t)
	if err := barrier.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}

	recovered := join(t, result)
	if recovered.err != nil {
		t.Fatal(recovered.err)
	}
	h.requireRecoveredAccount(t, recovered.result, "1001")
	if h.ids.Load() != 1002 {
		t.Fatal("same-key retry did not reach the claim after allocating its unused candidate ID")
	}
}
