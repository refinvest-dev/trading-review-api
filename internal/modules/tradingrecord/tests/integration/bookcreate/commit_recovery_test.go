package bookcreate_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

type queryStart func(*pgx.Conn, pgx.TraceQueryStartData)

func (trace queryStart) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	trace(conn, data)
	return ctx
}

func (queryStart) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (h *harness) creator(t *testing.T, pool *pgxpool.Pool) func(context.Context, command.Command) (command.Result, error) {
	t.Helper()
	runner, err := database.NewRunner(pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("Book recovery fixture cleanup failed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := record.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	create, err := module.NewBookCreator(runner, record.BookCreationOptions{
		NextID:         func(context.Context) (int64, error) { return h.ids.Add(1), nil },
		Now:            func() time.Time { return metadata },
		AuthorizeOwner: func(context.Context, string) (int64, error) { return 1, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return create
}

func (h *harness) loseBookCommit(t *testing.T, mode int32) (*postgres.CommitFaultConn, int32) {
	t.Helper()
	var backendPID int32
	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	cfg := h.pool.Config()
	cfg.ConnConfig.Tracer = queryStart(func(conn *pgx.Conn, data pgx.TraceQueryStartData) {
		// The allocator fixture uses no connection. Allocation happens after preflight commit.
		if data.SQL == "commit" && h.ids.Load() == 1001 && fault == nil {
			backendPID = int32(conn.PgConn().PID())
			fault = wire.Arm(mode, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, h.ctx, cfg)

	got, err := h.creator(t, wire.Pool)(h.ctx, request())
	if got != (command.Result{}) || !errors.Is(err, command.ErrOutcomeUnknown) ||
		!errors.Is(err, database.ErrCommitUnknown) || fault == nil || !fault.Triggered() ||
		fault.Sent() != (mode != postgres.CommitNotSent) {
		t.Fatalf("COMMIT transport failure did not produce an empty unknown result: %+v %v", got, err)
	}
	return fault, backendPID
}

func (h *harness) requireRecoveredBook(t *testing.T, got command.Result, id string) {
	t.Helper()
	cmd := request()
	if got.ID != id || got.AccountID != cmd.AccountID || got.Status != "ACTIVE" ||
		got.ReviewTimezone != cmd.ReviewTimezone || !got.CreatedAt.Equal(metadata) {
		t.Fatalf("unexpected recovered Book: %+v", got)
	}
	count := h.count(t, `SELECT count(*) FROM trading_idempotency i
JOIN trading_books b ON b.id=i.resource_id AND b.owner_member_id=i.owner_member_id
WHERE i.owner_member_id=$1 AND i.operation_id='createTradingBook' AND i.request_key=$2 AND b.account_id=$3 AND b.id::text=$4`,
		owner, cmd.Key, parentID, id)
	if count != 1 || h.count(t, "SELECT count(*) FROM trading_idempotency") != 1 ||
		h.count(t, "SELECT count(*) FROM trading_books") != 3 {
		t.Fatal("recovery did not converge to one Book and one completed mapping")
	}
}

func TestBookCommitLossRecoversWithOriginalKey(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mode        int32
		id          string
		allocations int64
	}{
		{"committed response hidden", postgres.CommitResponseHidden, "1001", 1001},
		{"commit not sent", postgres.CommitNotSent, "1002", 1002},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := setup(t)
			fault, _ := h.loseBookCommit(t, tc.mode)
			if tc.mode == postgres.CommitResponseHidden {
				if fault.Tag() != "COMMIT" {
					t.Fatal("PostgreSQL did not confirm the original commit")
				}
			} else {
				h.unchanged(t)
			}

			retry := h.creator(t, h.pool)
			got, err := retry(h.ctx, request())
			if err != nil || h.ids.Load() != tc.allocations {
				t.Fatal("same-key recovery failed or allocated another ID", err)
			}
			h.requireRecoveredBook(t, got, tc.id)
			if again, err := retry(h.ctx, request()); err != nil || again != got || h.ids.Load() != tc.allocations {
				t.Fatal("retry did not reuse the persisted mapping", err)
			}
			h.exec(t, updateAccess, false, owner, 1)
			if got, err := retry(h.ctx, request()); !errors.Is(err, command.ErrAuthorityDenied) || got != (command.Result{}) {
				t.Fatal("recovery bypassed current authority", err)
			}
		})
	}
}

const bookCommitGateDDL = `
CREATE FUNCTION wait_at_book_commit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext(TG_TABLE_SCHEMA), NEW.id::integer);
    RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER wait_at_book_commit
AFTER INSERT ON trading_books DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW EXECUTE FUNCTION wait_at_book_commit();`

func TestBookPendingCommitAndSameKeyRetry(t *testing.T) {
	h := setup(t)
	h.exec(t, bookCommitGateDDL)
	gate, err := h.other.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gate.Rollback(context.Background()) }()
	var gatePID int32
	if err := gate.QueryRow(h.ctx, "SELECT pg_backend_pid()").Scan(&gatePID); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Exec(h.ctx, "SELECT pg_advisory_xact_lock(hashtext(current_schema()), 1001)"); err != nil {
		t.Fatal(err)
	}

	_, originalPID := h.loseBookCommit(t, postgres.CommitResponseDetached)
	blocked(t, h, gatePID, originalPID)
	h.unchanged(t)

	controlPID := make(chan int32, 1)
	cfg := h.pool.Config()
	cfg.ConnConfig.Tracer = queryStart(func(conn *pgx.Conn, data pgx.TraceQueryStartData) {
		if strings.Contains(data.SQL, "FROM trading_account_controls") && strings.Contains(data.SQL, "FOR UPDATE") {
			select {
			case controlPID <- int32(conn.PgConn().PID()):
			default:
			}
		}
	})
	pool, err := pgxpool.NewWithConfig(h.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	retry := h.creator(t, pool)
	ctx, cancel := context.WithCancel(h.ctx)
	work := launch(func() (command.Result, error) { return retry(ctx, request()) })
	defer func() {
		cancel()
		_ = gate.Rollback(context.Background())
		joined(t, work)
	}()

	// The original uncommitted key was invisible to Lookup. The control stays locked.
	blocked(t, h, originalPID, pid(t, controlPID))
	h.unchanged(t)
	if err := gate.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}
	got := join(t, work)
	if got.err != nil || h.ids.Load() != 1002 {
		t.Fatal("retry did not advance through the miss to its final key claim", got.err)
	}
	h.requireRecoveredBook(t, got.result, "1001")
}
