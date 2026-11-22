package importpinorigin_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// Only armed after callback SQL, never during startup/authentication. The bounded
// response parser follows the existing transactions/txscope transport experiment.
type commitFaultConn struct {
	net.Conn
	mode      atomic.Int32
	triggered atomic.Bool
	sent      atomic.Bool
	detached  atomic.Bool
	tag       atomic.Value
	readMu    sync.Mutex
	afterIdle func()
}

const (
	commitPass int32 = iota
	commitNotSent
	commitResponseHidden
	commitResponseDetached
)

func (c *commitFaultConn) arm(mode int32, afterIdle func()) {
	c.afterIdle = afterIdle
	c.mode.Store(mode)
}

func (c *commitFaultConn) Write(p []byte) (int, error) {
	mode := c.mode.Load()
	if mode == commitResponseDetached && c.sent.Load() {
		// The broken proxy also loses client-side cleanup/Terminate traffic.
		return len(p), nil
	}
	if mode == commitNotSent {
		c.triggered.Store(true)
		_ = c.Conn.Close()
		return 0, io.ErrClosedPipe
	}
	if mode == commitResponseDetached {
		// Simulate a proxy that loses its client side while its DB side remains
		// alive. Only this fixture owns and eventually closes the real socket.
		c.detached.Store(true)
	}
	n, err := c.Conn.Write(p)
	if mode != commitPass && n == len(p) && err == nil {
		c.sent.Store(true)
	}
	if mode == commitResponseDetached && c.sent.Load() {
		c.triggered.Store(true)
		// Wake a reader that entered before arming; a read deadline does not send
		// CancelRequest or close the server side of this test-owned connection.
		_ = c.Conn.SetReadDeadline(time.Now())
	}
	return n, err
}

func (c *commitFaultConn) Close() error {
	if c.detached.Load() {
		return nil
	}
	return c.Conn.Close()
}

func (c *commitFaultConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if c.triggered.Load() {
		return 0, io.ErrUnexpectedEOF
	}
	if c.mode.Load() == commitResponseHidden {
		return c.hide(c.Conn)
	}

	n, err := c.Conn.Read(p)
	if c.triggered.Load() && c.mode.Load() == commitResponseDetached {
		return 0, io.ErrUnexpectedEOF
	}
	if n > 0 && c.mode.Load() == commitResponseHidden {
		return c.hide(io.MultiReader(bytes.NewReader(p[:n]), c.Conn))
	}
	return n, err
}

func (c *commitFaultConn) hide(reader io.Reader) (int, error) {
	for {
		var header [5]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return 0, err
		}
		size := int(binary.BigEndian.Uint32(header[1:]))
		if size < 4 || size > 1<<20 {
			return 0, errors.New("invalid bounded fixture response frame")
		}
		body := make([]byte, size-4)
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
			return 0, errors.New("fixture backend was not idle after commit")
		}

		c.triggered.Store(true)
		if c.afterIdle != nil {
			c.afterIdle()
		}
		_ = c.Conn.Close()
		return 0, io.ErrUnexpectedEOF
	}
}

type commitWire struct {
	h          *harness
	pool       *pgxpool.Pool
	runner     *database.Runner
	latest     atomic.Pointer[commitFaultConn]
	blockDials atomic.Bool
}

func wireCommit(t *testing.T, h *harness) *commitWire {
	t.Helper()
	f := &commitWire{h: h}
	cfg := h.pool.Config()
	if cfg.ConnConfig.TLSConfig != nil {
		t.Fatal("fault fixture requires plaintext loopback integration DB")
	}
	for _, fallback := range cfg.ConnConfig.Fallbacks {
		if fallback.TLSConfig != nil {
			t.Fatal("fault fixture forbids TLS fallback")
		}
	}
	cfg.MaxConns, cfg.MinConns = 1, 0
	cfg.HealthCheckPeriod = time.Hour
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	var mu sync.Mutex
	var sockets []*commitFaultConn
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		if f.blockDials.Load() {
			// pgconn async cleanup can open a CancelRequest connection. This
			// asymmetric proxy fixture drops that path as well as Terminate.
			return nil, errors.New("fixture proxy drops cancellation/reconnect")
		}
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		wrapped := &commitFaultConn{Conn: conn}
		mu.Lock()
		sockets = append(sockets, wrapped)
		mu.Unlock()
		f.latest.Store(wrapped)
		return wrapped, nil
	}
	pool, err := pgxpool.NewWithConfig(h.ctx, cfg)
	if err != nil {
		t.Fatal("fault pool creation failed (configuration suppressed)")
	}
	f.pool = pool
	t.Cleanup(func() {
		// Close even detached sockets before the schema/pool cleanup registered
		// by setup. The mutex is not held while closing or waiting on the pool.
		mu.Lock()
		owned := append([]*commitFaultConn(nil), sockets...)
		mu.Unlock()
		for _, conn := range owned {
			_ = conn.Conn.Close()
		}
		pool.Close()
	})
	if err := pool.Ping(h.ctx); err != nil {
		t.Fatal("fault pool readiness failed (configuration suppressed)")
	}
	f.runner, err = database.NewRunner(pool, database.Options{
		CleanupTimeout: 3 * time.Second,
		ObserveCleanup: func(error) { t.Error("fault fixture cleanup failed; details suppressed") },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type commitAttempt struct {
	result receipt
	err    error
	pid    int32
	calls  int
	conn   *commitFaultConn
	scope  *database.Scope
}

func (f *commitWire) admit(ctx context.Context, req request, p prepared, mode int32, afterIdle func()) commitAttempt {
	var attempt commitAttempt
	work := *f.h
	work.ctx, work.pool, work.runner = ctx, f.pool, f.runner
	attempt.result, attempt.err = work.receiptTx(func(ctx context.Context, s store) (receipt, error) {
		attempt.calls++
		attempt.scope = s.scope
		if err := s.scope.Scan(ctx, f.pool, "SELECT pg_backend_pid()", nil, &attempt.pid); err != nil {
			return receipt{}, err
		}
		staged, err := s.admit(ctx, req, &p, nil)
		if err != nil {
			return receipt{}, err
		}
		attempt.conn = f.latest.Load()
		if mode == commitResponseDetached {
			f.blockDials.Store(true)
		}
		attempt.conn.arm(mode, afterIdle)
		return staged, nil
	})
	return attempt
}

func (f *commitWire) requireUnknown(t *testing.T, attempt commitAttempt) {
	t.Helper()
	if !errors.Is(attempt.err, database.ErrCommitUnknown) || attempt.calls != 1 ||
		attempt.result != (receipt{}) || attempt.conn == nil || !attempt.conn.triggered.Load() {
		t.Fatalf("transport fault did not preserve UNKNOWN/zero result/single callback: %v", attempt.err)
	}
	if _, err := attempt.scope.Exec(context.Background(), f.pool, "SELECT 1"); !errors.Is(err, database.ErrClosed) {
		t.Fatalf("failed transaction capability remained usable: %v", err)
	}
}

func (f *commitWire) replaced(t *testing.T, pid int32) {
	t.Helper()
	f.blockDials.Store(false)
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
		if gone && f.pool.Stat().AcquiredConns() == 0 {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("failed backend/connection lease did not clean up")
		}
	}
	var replacement int32
	if err := f.pool.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&replacement); err != nil || replacement == pid {
		t.Fatalf("fault pool did not replace failed backend: %v", err)
	}
}
