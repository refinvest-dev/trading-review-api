package importpinorigin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

type commitWire struct {
	h      *harness
	wire   *postgres.CommitWire
	runner *database.Runner
}

func wireCommit(t *testing.T, h *harness) *commitWire {
	t.Helper()
	wire := postgres.OpenCommitWire(t, h.ctx, h.pool.Config())
	runner, err := database.NewRunner(wire.Pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("fault fixture cleanup failed; details suppressed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	return &commitWire{h: h, wire: wire, runner: runner}
}

type commitAttempt struct {
	result receipt
	err    error
	pid    int32
	calls  int
	conn   *postgres.CommitFaultConn
	scope  *database.Scope
}

func (f *commitWire) admit(ctx context.Context, req request, p prepared, mode int32, afterIdle func()) commitAttempt {
	var attempt commitAttempt
	work := *f.h
	work.ctx, work.pool, work.runner = ctx, f.wire.Pool, f.runner
	attempt.result, attempt.err = work.receiptTx(func(ctx context.Context, s store) (receipt, error) {
		attempt.calls++
		attempt.scope = s.scope
		if err := s.scope.Scan(ctx, f.wire.Pool, "SELECT pg_backend_pid()", nil, &attempt.pid); err != nil {
			return receipt{}, err
		}
		staged, err := s.admit(ctx, req, &p, nil)
		if err != nil {
			return receipt{}, err
		}
		attempt.conn = f.wire.Arm(mode, afterIdle)
		return staged, nil
	})
	return attempt
}

func (f *commitWire) requireUnknown(t *testing.T, attempt commitAttempt) {
	t.Helper()
	if !errors.Is(attempt.err, database.ErrCommitUnknown) || attempt.calls != 1 ||
		attempt.result != (receipt{}) || attempt.conn == nil || !attempt.conn.Triggered() {
		t.Fatalf("transport fault did not preserve UNKNOWN/zero result/single callback: %v", attempt.err)
	}
	if _, err := attempt.scope.Exec(context.Background(), f.wire.Pool, "SELECT 1"); !errors.Is(err, database.ErrClosed) {
		t.Fatalf("failed transaction capability remained usable: %v", err)
	}
}

func (f *commitWire) replaced(t *testing.T, pid int32) {
	t.Helper()
	f.wire.AllowDials()
	ctx, cancel := context.WithTimeout(f.h.ctx, 8*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var gone bool
		if err := f.h.other.QueryRow(ctx,
			"SELECT NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1 AND datname=current_database())", pid,
		).Scan(&gone); err != nil {
			t.Fatal(err)
		}
		if gone && f.wire.Pool.Stat().AcquiredConns() == 0 {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("failed backend/connection lease did not clean up")
		}
	}
	var replacement int32
	if err := f.wire.Pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&replacement); err != nil || replacement == pid {
		t.Fatalf("fault pool did not replace failed backend: %v", err)
	}
}
