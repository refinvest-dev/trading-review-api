package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"syscall"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// prepareRuntime owns one startup budget through resource/handler preparation
// and listener binding. Only completed preparation transfers ownership to Run.
// The two private I/O functions also allow faults at real phase boundaries to
// be tested without a mutable global or a public composition hook registry.
func prepareRuntime(
	ctx context.Context,
	cfg config.Config,
	logger *slog.Logger,
	openRuntime func(context.Context, config.Config, *slog.Logger) (*runtime, error),
	listen func(context.Context, string, string) (net.Listener, error),
) (*runtime, net.Listener, error) {
	if ctx == nil || logger == nil {
		return nil, nil, fmt.Errorf("runtime context and logger required")
	}
	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}

	startup, cancel := context.WithTimeout(ctx, cfg.StartupTimeout)
	defer cancel()
	if err := startup.Err(); err != nil {
		return nil, nil, err
	}

	r, err := openRuntime(startup, cfg, logger)
	if err != nil {
		logStartupFailure(logger, "resources", err)
		return nil, nil, err
	}
	if err := startup.Err(); err != nil {
		r.closeResources()
		return nil, nil, err
	}

	listener, err := listen(startup, "tcp", cfg.Address)
	if err != nil {
		logStartupFailure(logger, "listener", err)
		r.closeResources()
		if cause := startup.Err(); cause != nil {
			return nil, nil, cause
		}
		return nil, nil, fmt.Errorf("runtime listen failed")
	}
	if err := startup.Err(); err != nil {
		r.closeBeforeServe(listener)
		return nil, nil, err
	}

	return r, listener, nil
}

// open borrows an already bounded startup context. It neither renews its budget
// nor retains it in the returned runtime/handler.
func open(startup context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
	return openWithSettings(startup, cfg, logger, config.Settings{})
}

func openWithSettings(startup context.Context, cfg config.Config, logger *slog.Logger, settings config.Settings) (*runtime, error) {
	if startup == nil || logger == nil {
		return nil, fmt.Errorf("startup context and logger required")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := startup.Err(); err != nil {
		return nil, err
	}
	if _, bounded := startup.Deadline(); !bounded {
		return nil, fmt.Errorf("startup deadline required")
	}

	var owner ownerRuntime
	var pins config.ImportPins
	var analysis analysisRuntime
	if cfg.APIMode == config.OwnerQuery {
		var err error
		owner, err = readOwnerRuntime(startup, cfg.OwnerQueryFile, cfg.WriteTimeout)
		if err != nil {
			return nil, err
		}
		if owner.importCreateEnabled {
			pins, err = settings.ImportPins()
			if err != nil {
				return nil, errOwnerRuntime
			}
		}
		if owner.analysisAdmitEnabled {
			analysis.admission, err = settings.AnalysisAdmission()
			if err != nil {
				return nil, errOwnerRuntime
			}
		}
	}

	pool, err := database.Open(startup, cfg.DatabaseURL, "trading-review-"+cfg.Role, cfg.MaxConns)
	if err != nil {
		return nil, err
	}
	transactions := database.Options{CleanupTimeout: cfg.CleanupTimeout, ObserveCleanup: func(err error) {
		code := "rollback_cleanup_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			code = "rollback_cleanup_deadline"
		}
		logger.Error("database_cleanup", "code", code)
	}}
	runner, err := database.NewRunner(pool, transactions)
	if err != nil {
		pool.Close()
		return nil, err
	}

	r := &runtime{cfg: cfg, logger: logger, pool: pool, runner: runner}
	if cfg.RawRecovery != nil {
		recovery, err := prepareRawRecoveryWorker(startup, pool, runner, *cfg.RawRecovery)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.rawRecovery = recovery
	}
	if cfg.BookDeletion != nil {
		loop, err := prepareBookDeletionLoop(startup, pool, runner, *cfg.BookDeletion)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.deletion = loop
	}
	if cfg.AccountDeletion != nil {
		loop, err := prepareAccountDeletionLoop(startup, pool, runner, *cfg.AccountDeletion)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.deletion = loop
	}
	if cfg.SessionDeletion != nil {
		loop, err := prepareSessionDeletionLoop(startup, pool, runner, *cfg.SessionDeletion)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.deletion = loop
	}
	if cfg.RawArtifactDelete != nil {
		loop, err := prepareRawArtifactDeletionLoop(startup, pool, runner, *cfg.RawArtifactDelete)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.deletion = loop
	}
	if cfg.Normalization != nil {
		worker, err := prepareNormalizationWorker(startup, pool, runner, *cfg.Normalization, cfg.DrainTimeout)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.jobs = worker
	}
	if cfg.Analysis != nil {
		worker, err := prepareAnalysisWorker(startup, pool, runner, *cfg.Analysis, cfg.DrainTimeout, logger)
		if err != nil {
			r.closeResources()
			return nil, err
		}
		r.jobs = worker
	}
	r.handler = r.healthHandler()
	if cfg.APIMode == config.OwnerQuery {
		if owner.analysisReadEnabled {
			transactions.Isolation = pgx.RepeatableRead
			analysis.snapshot, err = database.NewRunner(pool, transactions)
			if err != nil {
				r.closeResources()
				return nil, err
			}
		}
		handler, close, err := newOwnerRuntimeHTTP(startup, pool, runner, owner, pins, analysis, logger)
		if err != nil {
			pool.Close()
			if cause := startup.Err(); cause != nil {
				return nil, cause
			}
			return nil, errOwnerRuntime
		}
		r.ownerClose = close
		if owner.artifactGrantsEnabled {
			var closeGrants func() error
			handler, closeGrants, err = prepareArtifactGrantRoute(startup, pool, runner, owner.artifactGrants, handler)
			if err != nil {
				r.closeResources()
				if cause := startup.Err(); cause != nil {
					return nil, cause
				}
				return nil, errOwnerRuntime
			}
			r.ownerClose = func() {
				_ = closeGrants()
				close()
			}
		}
		if owner.analysisGrantsEnabled {
			var closeInputGrants func()
			handler, closeInputGrants, err = prepareAnalysisInputGrantRoute(startup, pool, runner, owner.analysisGrants,
				handler)
			if err != nil {
				r.closeResources()
				if cause := startup.Err(); cause != nil {
					return nil, cause
				}
				return nil, errOwnerRuntime
			}
			closeOwner := r.ownerClose
			r.ownerClose = func() {
				closeInputGrants()
				closeOwner()
			}
		}
		r.tlsConfig = owner.tls
		r.maxConnections = owner.maxConnections
		health := r.handler
		r.handler = http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			if (request.Method == http.MethodGet || request.Method == http.MethodHead) &&
				(request.URL.Path == "/livez" || request.URL.Path == "/readyz") && request.URL.RawPath == "" {
				health.ServeHTTP(w, request)
				return
			}
			handler.ServeHTTP(w, request)
		})
	}
	if err := startup.Err(); err != nil {
		r.closeResources()
		return nil, err
	}
	return r, nil
}

// No handler has started, so these owned resources can be closed immediately.
func (r *runtime) closeBeforeServe(listener net.Listener) {
	if err := listener.Close(); err != nil {
		r.logger.Error("startup_cleanup", "code", "listener_close_failed")
	}
	r.closeResources()
}

// Log only fixed phase metadata and an optional numeric OS code. Error strings,
// unwrap chains, configured addresses and credentials are never logged here.
func logStartupFailure(logger *slog.Logger, stage string, err error) {
	attributes := []any{"code", "RUNTIME_STARTUP_FAILED", "stage", stage}
	var number syscall.Errno
	if errors.As(err, &number) {
		attributes = append(attributes, "os_error_code", uint64(number))
	}
	logger.Error("startup_failed", attributes...)
}
