// Package bootstrap owns process composition and resource lifetime only.
package bootstrap

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpserver"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

var errWorkerUndrained = errors.New("worker loop did not join")

type runtime struct {
	cfg            config.Config
	logger         *slog.Logger
	pool           *pgxpool.Pool
	runner         *database.Runner
	handler        http.Handler
	ownerClose     func()
	rawRecovery    *rawRecoveryWorker
	deletion       *deletionLoop
	normalization  *normalizationWorker
	tlsConfig      *tls.Config
	maxConnections int
	draining       atomic.Bool
}

func (r *runtime) healthHandler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, request *http.Request, ready bool) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		status := http.StatusOK
		body := "ok"
		if !ready {
			status = http.StatusServiceUnavailable
			body = "not_ready"
		}

		w.WriteHeader(status)
		if request.Method != http.MethodHead {
			_, _ = fmt.Fprintf(w, "{\"status\":\"%s\"}\n", body)
		}
	}
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, request *http.Request) { write(w, request, true) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, request *http.Request) {
		if r.draining.Load() || (r.cfg.Role == config.Worker && !r.workerReady()) {
			write(w, request, false)
			return
		}

		probe, cancel := context.WithTimeout(request.Context(), r.cfg.ProbeTimeout)
		defer cancel()

		write(w, request, database.Readiness(probe, r.pool, r.runner) == nil)
	})
	return mux
}

func (r *runtime) workerReady() bool {
	return (r.rawRecovery != nil && r.rawRecovery.ready.Load()) ||
		(r.deletion != nil && r.deletion.ready.Load()) ||
		(r.normalization != nil && r.normalization.ready())
}

func (r *runtime) serve(ctx context.Context, listener net.Listener) error {
	var workerDone <-chan struct{}
	stopWorker := func() {}
	unjoined := "raw_recovery_not_joined"
	joinTimeout := r.cfg.ForceJoinTimeout
	if r.rawRecovery != nil || r.deletion != nil || r.normalization != nil {
		var workerCtx context.Context
		workerCtx, stopWorker = context.WithCancel(ctx)
		defer stopWorker()
		if r.normalization != nil {
			// This Worker finishes its running ticks within the drain budget before it cancels them.
			unjoined, joinTimeout = "normalization_not_joined", r.cfg.DrainTimeout+r.cfg.ForceJoinTimeout
			workerDone = r.normalization.start(workerCtx, r.logger)
		} else if r.deletion != nil {
			unjoined = r.deletion.name + "_not_joined"
			workerDone = r.deletion.start(workerCtx, r.logger)
		} else {
			workerDone = r.rawRecovery.start(workerCtx, r.logger)
		}
	} else if r.cfg.Role == config.Worker {
		r.logger.Warn("worker_standby", "code", "no_jobs_registered")
	}

	r.logger.Info("listening", "address", listener.Addr().String())
	err := httpserver.Serve(ctx, listener, r.handler, httpserver.Options{
		ReadHeaderTimeout: r.cfg.ReadHeaderTimeout,
		WriteTimeout:      r.cfg.WriteTimeout,
		IdleTimeout:       r.cfg.IdleTimeout,
		DrainTimeout:      r.cfg.DrainTimeout,
		ForceJoinTimeout:  r.cfg.ForceJoinTimeout,
		ErrorLog:          logging.HTTPErrorLog(r.logger),
		TLSConfig:         r.tlsConfig,
		MaxConnections:    r.maxConnections,
		OnDrain: func() {
			r.draining.Store(true)
			stopWorker()
			r.logger.Info("draining")
		},
	})
	stopWorker()
	workerErr := joinWorker(workerDone, joinTimeout)
	if workerErr != nil {
		r.logger.Error("shutdown_failed", "code", unjoined)
		return errors.Join(err, workerErr)
	}
	if errors.Is(err, httpserver.ErrUndrained) {
		// Do not close a pool still owned by unjoined handlers. Main exits nonzero.
		r.logger.Error("shutdown_failed", "code", "handlers_not_joined")
		return err
	}

	r.closeResources()
	r.logger.Info("stopped")
	return err
}

func (r *runtime) closeResources() {
	if r.normalization != nil {
		r.normalization.close()
		r.normalization = nil
	}
	if r.deletion != nil {
		r.deletion.close()
		r.deletion = nil
	}
	if r.rawRecovery != nil {
		if err := r.rawRecovery.close(); err != nil {
			r.logger.Error("shutdown_failed", "code", "raw_recovery_close_failed")
		}
		r.rawRecovery = nil
	}
	if r.ownerClose != nil {
		r.ownerClose()
		r.ownerClose = nil
	}
	r.pool.Close()
}

func joinWorker(done <-chan struct{}, timeout time.Duration) error {
	if done == nil {
		return nil
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
		return nil
	case <-timer.C:
		return errWorkerUndrained
	}
}

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	return run(ctx, cfg, logger, open)
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger, openRuntime func(context.Context, config.Config, *slog.Logger) (*runtime, error)) error {
	if ctx == nil {
		return fmt.Errorf("runtime context required")
	}
	if ctx.Err() != nil {
		return nil
	}

	listenConfig := net.ListenConfig{}
	r, listener, err := prepareRuntime(ctx, cfg, logger, openRuntime, listenConfig.Listen)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if ctx.Err() != nil {
		r.closeBeforeServe(listener)
		return nil
	}

	return r.serve(ctx, listener)
}

// Main keeps cmd entrypoints limited to signals, process exit and composition.
func Main(ctx context.Context, role string, lookup func(string) (string, bool), writer io.Writer) int {
	cfg := config.Config{Role: role}
	settings, err := config.ReadSettings(".env", lookup)
	if err == nil {
		cfg, err = settings.Runtime(role)
	}
	logger := logging.New(writer, cfg.LogLevel, role)
	if err != nil {
		logger.Error("configuration_invalid", "code", "CONFIG_INVALID")
		return 1
	}

	openRuntime := func(startup context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
		return openWithSettings(startup, cfg, logger, settings)
	}
	if err = run(ctx, cfg, logger, openRuntime); err != nil {
		logger.Error("process_failed", "code", "RUNTIME_FAILED")
		return 1
	}

	return 0
}
