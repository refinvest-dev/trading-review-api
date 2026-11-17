package txscope_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/dbretry"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/testdb"
	"github.com/refinvest-dev/trading-review-api/experiments/transactions/internal/txscope"
)

const (
	passThrough int32 = iota
	cutBeforeWrite
	hideResponse
	stallResponse
)

// faultConn is a test-only plaintext transport wrapper around a real TCP socket.
// It arms after callback SQL finishes, so it never examines startup/auth bytes.
type faultConn struct {
	net.Conn
	mode      atomic.Int32
	triggered atomic.Bool
	tag       atomic.Value
	readMu    sync.Mutex
	afterIdle func() // configured before arming, invoked only by the read owner
}

func (c *faultConn) arm(mode int32, afterIdle func()) {
	c.afterIdle = afterIdle
	c.mode.Store(mode)
}

func (c *faultConn) Write(p []byte) (int, error) {
	if c.mode.Load() == cutBeforeWrite {
		c.triggered.Store(true)
		_ = c.Conn.Close()
		return 0, io.ErrClosedPipe
	}

	return c.Conn.Write(p)
}

func (c *faultConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if c.triggered.Load() {
		return 0, io.ErrUnexpectedEOF
	}

	mode := c.mode.Load()
	if mode == hideResponse || mode == stallResponse {
		return c.drain(c.Conn, mode)
	}

	n, err := c.Conn.Read(p)
	mode = c.mode.Load()
	// Covers a background reader that entered Read just before the fault armed.
	if n > 0 && (mode == hideResponse || mode == stallResponse) {
		return c.drain(io.MultiReader(bytes.NewReader(p[:n]), c.Conn), mode)
	}

	return n, err
}

func (c *faultConn) drain(reader io.Reader, mode int32) (int, error) {
	for {
		var header [5]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return 0, err
		}

		length := int(binary.BigEndian.Uint32(header[1:]))
		if length < 4 || length > 1<<20 {
			return 0, fmt.Errorf("invalid bounded fixture protocol frame")
		}

		body := make([]byte, length-4)
		if _, err := io.ReadFull(reader, body); err != nil {
			return 0, err
		}

		if header[0] == 'C' {
			c.tag.Store(string(bytes.TrimSuffix(body, []byte{0})))
		}
		if header[0] != 'Z' {
			continue
		}

		if len(body) != 1 || body[0] != 'I' {
			return 0, fmt.Errorf("expected idle backend after transaction")
		}

		c.triggered.Store(true)
		if c.afterIdle != nil {
			c.afterIdle()
		}

		if mode == stallResponse {
			// Keep real bytes from pgx until its cleanup deadline interrupts Read.
			var scratch [1]byte

			for {
				if _, err := c.Conn.Read(scratch[:]); err != nil {
					_ = c.Conn.Close()
					return 0, err
				}
			}
		}

		_ = c.Conn.Close()
		return 0, io.ErrUnexpectedEOF
	}
}

type wireFixture struct {
	pool   *pgxpool.Pool
	clean  *pgxpool.Pool
	latest atomic.Pointer[faultConn]
}

func wire(t *testing.T) *wireFixture {
	t.Helper()
	db := testdb.Open(t)
	f := &wireFixture{clean: db.Other}
	cfg := db.Pool.Config()
	if cfg.ConnConfig.TLSConfig != nil {
		t.Fatal("wire fixture requires plaintext loopback integration DB")
	}

	cfg.MaxConns = 1
	cfg.MinConns = 0
	cfg.HealthCheckPeriod = time.Hour
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}

		wrapped := &faultConn{Conn: conn}
		f.latest.Store(wrapped)
		return wrapped, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("fault pool setup failed")
	}

	f.pool = pool
	t.Cleanup(pool.Close)
	if err = pool.Ping(ctx); err != nil {
		t.Fatal("fault pool readiness failed (configuration suppressed)")
	}

	return f
}

func (f *wireFixture) rows(t *testing.T, key string, want int64) {
	t.Helper()
	var count int64
	if err := f.clean.QueryRow(context.Background(), "SELECT count(*) FROM operations WHERE key=$1", key).Scan(&count); err != nil {
		t.Fatal(err)
	}

	if count != want {
		t.Fatalf("durable key %s: got %d, want %d", key, count, want)
	}
}

func (f *wireFixture) returned(t *testing.T, oldPID int32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		var gone bool
		if err := f.clean.QueryRow(
			ctx,
			"SELECT NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1 AND datname=current_database())",
			oldPID,
		).Scan(&gone); err != nil {
			t.Fatal(err)
		}

		if gone && f.pool.Stat().AcquiredConns() == 0 {
			break
		}

		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("failed connection/lease did not clean up")
		}
	}

	var newPID int32
	if err := f.pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&newPID); err != nil {
		t.Fatal("pool did not reconnect after fault")
	}

	if oldPID == newPID {
		t.Fatal("failed backend was reused")
	}
}

func TestTransportLossRecoversCommitOutcomeWithoutRetry(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode int32
		want int64
	}{{"request_not_sent", cutBeforeWrite, 0}, {"server_committed_response_hidden", hideResponse, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := wire(t)
			runner := txscope.New(f.pool)
			calls := 0
			var pid int32
			var failed *faultConn
			err := dbretry.Run(context.Background(), 2, runner.Run, func(ctx context.Context, s *txscope.Scope) error {
				calls++
				if err := s.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
					return err
				}

				if _, err := s.Exec(ctx, f.pool, "INSERT INTO operations(key) VALUES($1)", tc.name); err != nil {
					return err
				}

				failed = f.latest.Load()
				failed.arm(tc.mode, nil)
				return nil
			})
			if !errors.Is(err, txscope.ErrCommitUnknown) || calls != 1 || failed == nil || !failed.triggered.Load() {
				t.Fatalf("commit loss retried or not classified: calls=%d, err=%v", calls, err)
			}
			if tc.want == 1 && failed.tag.Load() != "COMMIT" {
				t.Fatal("server commit was not observed at transport boundary")
			}

			f.returned(t, pid)
			f.rows(t, tc.name, tc.want)
		})
	}
}

func TestCancellationAfterServerCommitDoesNotProveRollback(t *testing.T) {
	f := wire(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var pid int32
	var failed *faultConn
	err := txscope.New(f.pool).Run(ctx, func(ctx context.Context, s *txscope.Scope) error {
		if err := s.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
			return err
		}

		if _, err := s.Exec(ctx, f.pool, "INSERT INTO operations(key) VALUES('cancel-after-commit')"); err != nil {
			return err
		}

		failed = f.latest.Load()
		failed.arm(hideResponse, cancel)
		return nil
	})
	if ctx.Err() != context.Canceled ||
		!errors.Is(err, txscope.ErrCommitUnknown) ||
		failed.tag.Load() != "COMMIT" {
		t.Fatalf("cancelled commit outcome misclassified: %v", err)
	}

	f.returned(t, pid)
	f.rows(t, "cancel-after-commit", 1)
}

func TestRollbackTransportFailurePreservesCauseAndDiscardsConnection(t *testing.T) {
	for _, mode := range []int32{cutBeforeWrite, hideResponse} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			f := wire(t)
			cause := errors.New("callback rejected")
			var observed error
			var pid int32
			var failed *faultConn
			runner := txscope.New(f.pool, txscope.WithCleanupObserver(func(err error) { observed = err }))
			err := runner.Run(context.Background(), func(ctx context.Context, s *txscope.Scope) error {
				if err := s.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
					return err
				}

				if _, err := s.Exec(ctx, f.pool, "INSERT INTO operations(key) VALUES('rollback-loss')"); err != nil {
					return err
				}

				failed = f.latest.Load()
				failed.arm(mode, nil)
				return cause
			})
			if !errors.Is(err, cause) ||
				!errors.Is(err, txscope.ErrRollbackCleanup) ||
				!errors.Is(observed, txscope.ErrRollbackCleanup) ||
				dbretry.Retryable(err) {
				t.Fatalf("cleanup lost cause or allowed retry: %v", err)
			}

			if !failed.triggered.Load() || (mode == hideResponse && failed.tag.Load() != "ROLLBACK") {
				t.Fatal("real rollback fault was not reached")
			}

			f.returned(t, pid)
			f.rows(t, "rollback-loss", 0)
		})
	}
}

func TestPanicAndRollbackTransportFailureRemainObservable(t *testing.T) {
	f := wire(t)
	marker := &struct{}{}
	var observed error
	var pid int32
	var saved *txscope.Scope
	runner := txscope.New(f.pool, txscope.WithCleanupObserver(func(err error) { observed = err }))
	func() {
		defer func() {
			if recover() != marker {
				t.Error("original panic value lost")
			}
		}()

		_ = runner.Run(context.Background(), func(ctx context.Context, s *txscope.Scope) error {
			saved = s
			if err := s.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
				return err
			}

			if _, err := s.Exec(ctx, f.pool, "INSERT INTO operations(key) VALUES('panic-loss')"); err != nil {
				return err
			}

			f.latest.Load().arm(hideResponse, nil)
			panic(marker)
		})
		t.Error("panic swallowed")
	}()
	if !errors.Is(observed, txscope.ErrRollbackCleanup) {
		t.Fatal("panic cleanup failure not reported")
	}

	if _, err := saved.Exec(context.Background(), f.pool, "SELECT 1"); !errors.Is(err, txscope.ErrClosed) {
		t.Fatal("panic scope remained active")
	}

	f.returned(t, pid)
	f.rows(t, "panic-loss", 0)
}

func TestRollbackCleanupHasIndependentDeadline(t *testing.T) {
	f := wire(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var observed error
	var pid int32
	var failed *faultConn
	runner := txscope.New(f.pool, txscope.WithCleanupObserver(func(err error) { observed = err }))
	err := runner.Run(ctx, func(ctx context.Context, s *txscope.Scope) error {
		if err := s.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &pid); err != nil {
			return err
		}

		if _, err := s.Exec(ctx, f.pool, "INSERT INTO operations(key) VALUES('cleanup-deadline')"); err != nil {
			return err
		}

		failed = f.latest.Load()
		failed.arm(stallResponse, nil)
		cancel()
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) ||
		!errors.Is(err, txscope.ErrRollbackCleanup) ||
		!errors.Is(observed, context.DeadlineExceeded) {
		t.Fatalf("cleanup deadline/cause missing: %v", err)
	}

	if !failed.triggered.Load() || failed.tag.Load() != "ROLLBACK" {
		t.Fatal("cancelled request prevented independent rollback I/O")
	}

	f.returned(t, pid)
	f.rows(t, "cleanup-deadline", 0)
}
