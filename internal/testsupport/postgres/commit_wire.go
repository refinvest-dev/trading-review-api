package postgres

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

	"github.com/jackc/pgx/v5/pgxpool"
)

// Only armed after callback SQL, never during startup/authentication. The bounded
// response parser follows the existing transactions/txscope transport experiment.
type CommitFaultConn struct {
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
	CommitNotSent
	CommitResponseHidden
	CommitResponseDetached
)

func (c *CommitFaultConn) arm(mode int32, afterIdle func()) {
	c.afterIdle = afterIdle
	c.mode.Store(mode)
}

func (c *CommitFaultConn) Write(p []byte) (int, error) {
	mode := c.mode.Load()
	if mode == CommitResponseDetached && c.sent.Load() {
		// The broken proxy also loses client-side cleanup/Terminate traffic.
		return len(p), nil
	}
	if mode == CommitNotSent {
		c.triggered.Store(true)
		_ = c.Conn.Close()
		return 0, io.ErrClosedPipe
	}
	if mode == CommitResponseDetached {
		// Simulate a proxy that loses its client side while its DB side remains
		// alive. Only this fixture owns and eventually closes the real socket.
		c.detached.Store(true)
	}
	n, err := c.Conn.Write(p)
	if mode != commitPass && n == len(p) && err == nil {
		c.sent.Store(true)
	}
	if mode == CommitResponseDetached && c.sent.Load() {
		c.triggered.Store(true)
		// Wake a reader that entered before arming; a read deadline does not send
		// CancelRequest or close the server side of this test-owned connection.
		_ = c.Conn.SetReadDeadline(time.Now())
	}
	return n, err
}

func (c *CommitFaultConn) Close() error {
	if c.detached.Load() {
		return nil
	}
	return c.Conn.Close()
}

func (c *CommitFaultConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	if c.triggered.Load() {
		return 0, io.ErrUnexpectedEOF
	}
	if c.mode.Load() == CommitResponseHidden {
		return c.hide(c.Conn)
	}

	n, err := c.Conn.Read(p)
	if c.triggered.Load() && c.mode.Load() == CommitResponseDetached {
		return 0, io.ErrUnexpectedEOF
	}
	if n > 0 && c.mode.Load() == CommitResponseHidden {
		return c.hide(io.MultiReader(bytes.NewReader(p[:n]), c.Conn))
	}
	return n, err
}

func (c *CommitFaultConn) hide(reader io.Reader) (int, error) {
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

type CommitWire struct {
	Pool       *pgxpool.Pool
	latest     atomic.Pointer[CommitFaultConn]
	blockDials atomic.Bool
}

// OpenCommitWire keeps the caller's query mode. pgx sends the argument-free COMMIT via simple protocol.
func OpenCommitWire(t *testing.T, ctx context.Context, cfg *pgxpool.Config) *CommitWire {
	t.Helper()
	f := &CommitWire{}
	cfg = cfg.Copy()
	if cfg.ConnConfig.Database != "refinvest_integration" {
		t.Fatal("fault fixture requires integration DB")
	}
	checkHost := func(host string) {
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			t.Fatal("fault fixture requires loopback DB")
		}
	}
	checkHost(cfg.ConnConfig.Host)
	if cfg.ConnConfig.TLSConfig != nil {
		t.Fatal("fault fixture requires plaintext loopback integration DB")
	}
	for _, fallback := range cfg.ConnConfig.Fallbacks {
		checkHost(fallback.Host)
		if fallback.TLSConfig != nil {
			t.Fatal("fault fixture forbids TLS fallback")
		}
	}
	cfg.MaxConns, cfg.MinConns = 1, 0
	cfg.HealthCheckPeriod = time.Hour

	var mu sync.Mutex
	var sockets []*CommitFaultConn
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
		wrapped := &CommitFaultConn{Conn: conn}
		mu.Lock()
		sockets = append(sockets, wrapped)
		mu.Unlock()
		f.latest.Store(wrapped)
		return wrapped, nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("fault pool creation failed (configuration suppressed)")
	}
	f.Pool = pool
	t.Cleanup(func() {
		// Close even detached sockets before the schema/pool cleanup registered
		// by setup. The mutex is not held while closing or waiting on the pool.
		mu.Lock()
		owned := append([]*CommitFaultConn(nil), sockets...)
		mu.Unlock()
		for _, conn := range owned {
			_ = conn.Conn.Close()
		}
		pool.Close()
	})
	if err := pool.Ping(ctx); err != nil {
		t.Fatal("fault pool readiness failed (configuration suppressed)")
	}
	return f
}

// Arm affects the latest connection. Call it immediately before COMMIT.
func (f *CommitWire) Arm(mode int32, afterIdle func()) *CommitFaultConn {
	c := f.latest.Load()
	if mode == CommitResponseDetached {
		f.blockDials.Store(true)
	}
	c.arm(mode, afterIdle)
	return c
}

func (f *CommitWire) AllowDials() { f.blockDials.Store(false) }

func (c *CommitFaultConn) Triggered() bool { return c.triggered.Load() }
func (c *CommitFaultConn) Sent() bool      { return c.sent.Load() }
func (c *CommitFaultConn) Tag() string {
	tag, _ := c.tag.Load().(string)
	return tag
}
