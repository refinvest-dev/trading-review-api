package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpserver"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

func testStartup(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

type observedListener struct {
	net.Listener
	closed   atomic.Bool
	accepted atomic.Int64
	closeErr error
}

func (l *observedListener) Accept() (net.Conn, error) {
	l.accepted.Add(1)
	return l.Listener.Accept()
}

func (l *observedListener) Close() error {
	l.closed.Store(true)
	err := l.Listener.Close()
	if l.closeErr != nil {
		return l.closeErr
	}
	return err
}

func TestRuntimeStartupSharesOneBudgetAndReleasesPreparationContext(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	cfg.Address = "127.0.0.1:0"
	logger := logging.New(io.Discard, slog.LevelInfo, cfg.Role)
	var prepared context.Context
	openRuntime := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
		prepared = ctx
		return open(ctx, cfg, logger)
	}
	lc := net.ListenConfig{}
	listen := func(ctx context.Context, network, address string) (net.Listener, error) {
		if ctx != prepared {
			t.Fatal("listener received a renewed startup context")
		}
		listener, err := lc.Listen(ctx, network, address)
		if err != nil {
			t.Log("test-owned loopback bind failed", err)
		}
		return listener, err
	}

	r, listener, err := prepareRuntime(context.Background(), cfg, logger, openRuntime, listen)
	if err != nil {
		t.Fatal(err)
	}
	defer r.closeBeforeServe(listener)
	if prepared.Err() != context.Canceled {
		t.Fatal("startup context retained after preparation")
	}

	response := httptest.NewRecorder()
	r.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK {
		t.Fatal("request inherited finished startup context")
	}
}

func TestRuntimeStartupNeverExtendsParentDeadline(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	cfg.StartupTimeout = 2 * time.Hour
	parent, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	want, _ := parent.Deadline()
	openRuntime := func(ctx context.Context, _ config.Config, _ *slog.Logger) (*runtime, error) {
		if got, ok := ctx.Deadline(); !ok || got != want {
			t.Fatal("startup extended parent's deadline")
		}
		return nil, context.DeadlineExceeded
	}
	lc := net.ListenConfig{}
	if r, l, err := prepareRuntime(parent, cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role), openRuntime, lc.Listen); r != nil || l != nil || err != context.DeadlineExceeded {
		t.Fatal("failed preparation returned resources", err)
	}
}

func TestRuntimeStartupFailureClosesOwnedResourcesBeforeServing(t *testing.T) {
	for _, scenario := range []string{"canceled-before-open", "canceled-after-open", "bind-conflict", "deadline-during-bind", "canceled-after-bind", "close-error"} {
		t.Run(scenario, func(t *testing.T) {
			cfg := runtimeConfig(t, config.API)
			cfg.Address = "127.0.0.1:0"
			if scenario == "deadline-during-bind" {
				cfg.StartupTimeout = 2 * time.Second
			}
			if scenario == "bind-conflict" {
				occupied, err := net.Listen("tcp", cfg.Address)
				if err != nil {
					t.Fatal(err)
				}
				defer occupied.Close()
				cfg.Address = occupied.Addr().String()
			}
			var logs bytes.Buffer
			logger := logging.New(&logs, slog.LevelInfo, cfg.Role)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			if scenario == "canceled-before-open" {
				cancel()
			}
			var owned *runtime
			openRuntime := func(ctx context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
				var err error
				owned, err = open(ctx, cfg, logger)
				if err == nil && scenario == "canceled-after-open" {
					cancel()
				}
				return owned, err
			}
			var bound *observedListener
			listenCalled := false
			lc := net.ListenConfig{}
			listen := func(ctx context.Context, network, address string) (net.Listener, error) {
				listenCalled = true
				if scenario == "deadline-during-bind" {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				listener, err := lc.Listen(ctx, network, address)
				if err != nil {
					return nil, err
				}
				bound = &observedListener{Listener: listener}
				if scenario == "close-error" {
					bound.closeErr = errors.New("private-listener-close-cause")
				}
				cancel()
				return bound, nil
			}

			r, listener, err := prepareRuntime(parent, cfg, logger, openRuntime, listen)
			if err == nil || r != nil || listener != nil || strings.Contains(err.Error(), cfg.Address) {
				t.Fatal("startup failed open or leaked a partial resource", err)
			}
			if scenario == "bind-conflict" && err.Error() != "runtime listen failed" {
				t.Fatal("raw listener error escaped")
			}
			if scenario != "canceled-before-open" && owned == nil {
				t.Fatal("test never reached owned pool preparation", err)
			}
			if (scenario == "canceled-after-bind" || scenario == "close-error") && bound == nil {
				t.Fatal("test never reached successful listener binding", err)
			}
			if strings.HasPrefix(scenario, "canceled-") && !errors.Is(err, context.Canceled) {
				t.Fatal("test did not observe the intended cancellation", err)
			}
			if scenario == "deadline-during-bind" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("startup deadline was replaced", err)
			}
			if (scenario == "canceled-before-open" || scenario == "canceled-after-open") && listenCalled {
				t.Fatal("canceled startup attempted to bind")
			}
			if owned != nil {
				probe, stop := context.WithTimeout(context.Background(), time.Second)
				defer stop()
				if owned.pool.Stat().TotalConns() != 0 || owned.pool.Ping(probe) == nil {
					t.Fatal("startup leaked its owned pool")
				}
			}
			if bound != nil && (!bound.closed.Load() || bound.accepted.Load() != 0) {
				t.Fatal("canceled listener served or was left open")
			}
			if strings.Contains(logs.String(), "private-") || strings.Contains(logs.String(), cfg.DatabaseURL) {
				t.Fatal("startup cleanup exposed private input")
			}
			if scenario == "close-error" && !strings.Contains(logs.String(), "listener_close_failed") {
				t.Fatal("cleanup failure was unobserved")
			}
		})
	}
}

func TestRuntimeKeepsPoolOpenForUnjoinedHandler(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	cfg.Address = "127.0.0.1:0"
	cfg.DrainTimeout = 30 * time.Millisecond
	cfg.ForceJoinTimeout = 30 * time.Millisecond
	lc := net.ListenConfig{}
	r, listener, err := prepareRuntime(context.Background(), cfg, logging.New(io.Discard, slog.LevelInfo, cfg.Role), open, lc.Listen)
	if err != nil {
		t.Fatal(err)
	}
	started, release, joined := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	releaseHandler := func() { once.Do(func() { close(release) }) }
	r.handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		defer close(joined)
		close(started)
		<-release
	})
	ctx, cancel := context.WithCancel(context.Background())
	done, requested, served := make(chan error, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(served)
		done <- r.serve(ctx, listener)
	}()
	t.Cleanup(func() {
		cancel()
		releaseHandler()
		select {
		case <-joined:
		case <-time.After(3 * time.Second):
			t.Error("test handler did not join")
		}
		select {
		case <-requested:
		case <-time.After(3 * time.Second):
			t.Error("test request did not return")
		}
		select {
		case <-served:
		case <-time.After(3 * time.Second):
			t.Error("test server did not return")
		}
		r.pool.Close()
	})
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 3 * time.Second}
	go func() {
		defer close(requested)
		response, err := client.Get("http://" + listener.Addr().String())
		if err == nil {
			response.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("test request did not enter handler")
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, httpserver.ErrUndrained) {
			t.Fatal("unjoined handler was hidden", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runtime did not report failed join")
	}
	probe, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := r.pool.Ping(probe); err != nil {
		t.Fatal("pool closed while handler remained active", err)
	}
	releaseHandler()
}

type runtimeFailure struct {
	Code        string
	Stage       string
	OSErrorCode uint64
}

type runtimeEvents struct {
	listening chan string
	failures  chan runtimeFailure
}

func (w runtimeEvents) Write(raw []byte) (int, error) {
	var event struct {
		Message     string `json:"msg"`
		Address     string `json:"address"`
		Code        string `json:"code"`
		Stage       string `json:"stage"`
		OSErrorCode uint64 `json:"os_error_code"`
	}
	if json.Unmarshal(raw, &event) != nil {
		return len(raw), nil
	}
	if event.Message == "listening" {
		select {
		case w.listening <- event.Address:
		default:
		}
	}
	if event.Code == "RUNTIME_STARTUP_FAILED" && (event.Stage == "resources" || event.Stage == "listener") ||
		event.Message == "configuration_invalid" && event.Code == "CONFIG_INVALID" ||
		event.Message == "process_failed" && event.Code == "RUNTIME_FAILED" {
		select {
		case w.failures <- runtimeFailure{Code: event.Code, Stage: event.Stage, OSErrorCode: event.OSErrorCode}:
		default:
		}
	}
	return len(raw), nil
}

func TestMainStartsRealHealthServerAndStopsWithoutActivatingImport(t *testing.T) {
	cfg := runtimeConfig(t, config.API)
	t.Chdir(t.TempDir()) // Main reads one optional .env; use a test-owned directory.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := runtimeEvents{listening: make(chan string, 1), failures: make(chan runtimeFailure, 4)}
	var lookups atomic.Int64
	lookup := func(key string) (string, bool) {
		switch key {
		case "TRADING_REVIEW_DATABASE_URL":
			lookups.Add(1)
			return cfg.DatabaseURL, true
		case "TRADING_REVIEW_API_ADDR":
			return "127.0.0.1:0", true
		case "TRADING_REVIEW_IMPORT_PIN_DIRECTORY":
			return "unused-invalid-pin-path", true
		}
		return "", false
	}
	done, stopped := make(chan int, 1), make(chan struct{})
	go func() {
		defer close(stopped)
		done <- Main(ctx, config.API, lookup, events)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(3 * time.Second):
			t.Error("Main did not join")
		}
	})
	var address string
	select {
	case address = <-events.listening:
	case code := <-done:
		var causes []runtimeFailure
		for len(events.failures) > 0 {
			causes = append(causes, <-events.failures)
		}
		t.Fatalf("Main exited before listener publication: exit_code=%d failures=%+v", code, causes)
	case <-time.After(7 * time.Second):
		t.Fatal("Main did not publish health listener")
	}

	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 3 * time.Second}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/readyz", http.StatusOK},
		{http.MethodPost, "/imports", http.StatusNotFound},
	} {
		request, err := http.NewRequest(tc.method, "http://"+address+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.status {
			t.Fatal("health runtime changed its capability surface")
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 || lookups.Load() != 1 {
			t.Fatal("Main did not finish or repeated config lookup", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Main shutdown did not finish")
	}
	connection, err := net.DialTimeout("tcp", address, time.Second)
	if err == nil {
		connection.Close()
		t.Fatal("Main returned with listener still open")
	}
	// Windows exposes WSAECONNREFUSED (10061), rather than the synthetic POSIX
	// errno. Other socket failures must not count as proof of listener closure.
	refused := errors.Is(err, syscall.ECONNREFUSED) ||
		goruntime.GOOS == "windows" && errors.Is(err, syscall.Errno(10061))
	if !refused {
		t.Fatal("test could not confirm closed listener", err)
	}
}

func TestStartupDiagnosticsExposePhaseAndNumericCodeWithoutPrivateCause(t *testing.T) {
	var output bytes.Buffer
	logger := logging.New(&output, slog.LevelInfo, config.API)
	cause := errors.Join(errors.New("private-address-and-credential"), syscall.Errno(10014))
	logStartupFailure(logger, "listener", cause)
	if strings.Contains(output.String(), "private-") || strings.Contains(output.String(), cause.Error()) {
		t.Fatal("startup diagnostic exposed a raw error")
	}
	var event struct {
		Code        string `json:"code"`
		Stage       string `json:"stage"`
		OSErrorCode uint64 `json:"os_error_code"`
	}
	if err := json.Unmarshal(output.Bytes(), &event); err != nil || event.Code != "RUNTIME_STARTUP_FAILED" || event.Stage != "listener" || event.OSErrorCode != 10014 {
		t.Fatal("startup diagnostic lost safe phase/OS code")
	}
	output.Reset()
	logStartupFailure(logger, "resources", errors.New("private-resource-cause"))
	if strings.Contains(output.String(), "private-") || strings.Contains(output.String(), "os_error_code") {
		t.Fatal("non-OS error acquired a fabricated OS code")
	}
}

func TestMainFailureObserverDistinguishesConfigurationAndResources(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ name, url, wantCode, wantStage string }{
		{"configuration", "", "CONFIG_INVALID", ""},
		{"resources", "postgres://private-marker@[invalid", "RUNTIME_STARTUP_FAILED", "resources"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := runtimeEvents{listening: make(chan string, 1), failures: make(chan runtimeFailure, 4)}
			code := Main(context.Background(), config.API, func(key string) (string, bool) {
				if key == "TRADING_REVIEW_DATABASE_URL" {
					return tc.url, true
				}
				return "", false
			}, events)
			if code != 1 {
				t.Fatal("invalid startup did not fail")
			}
			select {
			case failure := <-events.failures:
				if failure.Code != tc.wantCode || failure.Stage != tc.wantStage || failure.OSErrorCode != 0 {
					t.Fatal("Main failure phase was ambiguous", failure)
				}
			default:
				t.Fatal("Main returned without safe failure evidence")
			}
			if len(events.listening) != 0 {
				t.Fatal("invalid Main published a listener")
			}
		})
	}
}
