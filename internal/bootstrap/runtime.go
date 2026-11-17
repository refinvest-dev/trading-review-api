// Package bootstrap owns process composition and resource lifetime only.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpserver"
	"github.com/refinvest-dev/trading-review-api/internal/platform/logging"
)

type runtime struct {
	cfg      config.Config
	logger   *slog.Logger
	pool     *pgxpool.Pool
	runner   *database.Runner
	draining atomic.Bool
}

func open(ctx context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
	if logger == nil {
		return nil, fmt.Errorf("runtime logger required")
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	startup, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()

	pool, err := database.Open(startup, cfg.DatabaseURL, "trading-review-"+cfg.Role, cfg.MaxConns)
	if err != nil {
		return nil, err
	}

	runner, err := database.NewRunner(pool, database.Options{CleanupTimeout: cfg.CleanupTimeout, ObserveCleanup: func(err error) {
		code := "rollback_cleanup_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "rollback_cleanup_deadline"
		}

		logger.Error("database_cleanup", "code", code)
	}})
	if err != nil {
		pool.Close()
		return nil, err
	}

	return &runtime{
		cfg:    cfg,
		logger: logger,
		pool:   pool,
		runner: runner,
	}, nil
}

func (r *runtime) handler() http.Handler {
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
		if r.draining.Load() || r.cfg.Role == config.Worker {
			write(w, request, false)
			return
		}

		probe, cancel := context.WithTimeout(request.Context(), r.cfg.ProbeTimeout)
		defer cancel()

		write(w, request, database.Readiness(probe, r.pool, r.runner) == nil)
	})
	return mux
}

func (r *runtime) serve(ctx context.Context, listener net.Listener) error {
	if r.cfg.Role == config.Worker {
		r.logger.Warn("worker_standby", "code", "no_jobs_registered")
	}

	r.logger.Info("listening", "address", listener.Addr().String())
	err := httpserver.Serve(ctx, listener, r.handler(), httpserver.Options{
		ReadHeaderTimeout: r.cfg.ReadHeaderTimeout,
		WriteTimeout:      r.cfg.WriteTimeout,
		IdleTimeout:       r.cfg.IdleTimeout,
		DrainTimeout:      r.cfg.DrainTimeout,
		ForceJoinTimeout:  r.cfg.ForceJoinTimeout,
		ErrorLog:          logging.HTTPErrorLog(r.logger),
		OnDrain: func() {
			r.draining.Store(true)
			r.logger.Info("draining")
		},
	})
	if errors.Is(err, httpserver.ErrUndrained) {
		// Do not close a pool still owned by unjoined handlers. Main exits nonzero.
		r.logger.Error("shutdown_failed", "code", "handlers_not_joined")
		return err
	}

	r.pool.Close()
	r.logger.Info("stopped")
	return err
}

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if ctx.Err() != nil {
		return nil
	}

	r, err := open(ctx, cfg, logger)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}

		return err
	}

	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		r.pool.Close()
		return fmt.Errorf("runtime listen failed")
	}

	return r.serve(ctx, listener)
}

// Main keeps cmd entrypoints limited to signals, process exit and composition.
func Main(ctx context.Context, role string, lookup func(string) (string, bool), writer io.Writer) int {
	cfg, err := config.LoadWithDotEnv(role, ".env", lookup)
	logger := logging.New(writer, cfg.LogLevel, role)
	if err != nil {
		logger.Error("configuration_invalid", "code", "CONFIG_INVALID")
		return 1
	}

	if err = Run(ctx, cfg, logger); err != nil {
		logger.Error("process_failed", "code", "RUNTIME_FAILED")
		return 1
	}

	return 0
}
