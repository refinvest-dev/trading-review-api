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
	"github.com/jackc/pgx/v5/pgxpool"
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
	if err := checkOpen(startup, cfg, logger); err != nil {
		return nil, err
	}
	owner, err := readOwnerInputs(startup, cfg, settings)
	if err != nil {
		return nil, err
	}

	r, err := openDatabase(startup, cfg, logger)
	if err != nil {
		return nil, err
	}
	if err := r.prepare(startup, owner); err != nil {
		r.closeResources()
		return nil, err
	}

	return r, nil
}

func checkOpen(startup context.Context, cfg config.Config, logger *slog.Logger) error {
	if startup == nil || logger == nil {
		return fmt.Errorf("startup context and logger required")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := startup.Err(); err != nil {
		return err
	}
	if _, bounded := startup.Deadline(); !bounded {
		return fmt.Errorf("startup deadline required")
	}

	return nil
}

// ownerInputs is what the owner API reads before the database opens. It stays empty in every other mode.
type ownerInputs struct {
	ownerRuntime
	pins     config.ImportPins
	analysis analysisRuntime
}

func readOwnerInputs(startup context.Context, cfg config.Config, settings config.Settings) (ownerInputs, error) {
	if cfg.APIMode != config.OwnerQuery {
		return ownerInputs{}, nil
	}

	selection, err := readOwnerRuntime(startup, cfg.OwnerQueryFile, cfg.WriteTimeout)
	if err != nil {
		return ownerInputs{}, err
	}
	owner := ownerInputs{ownerRuntime: selection}
	if owner.importCreateEnabled {
		owner.pins, err = settings.ImportPins()
		if err != nil {
			return ownerInputs{}, errOwnerRuntime
		}
	}
	if owner.analysisAdmitEnabled {
		owner.analysis.admission, err = settings.AnalysisAdmission()
		if err != nil {
			return ownerInputs{}, errOwnerRuntime
		}
	}

	return owner, nil
}

func openDatabase(startup context.Context, cfg config.Config, logger *slog.Logger) (*runtime, error) {
	pool, err := database.Open(startup, cfg.DatabaseURL, "trading-review-"+cfg.Role, cfg.MaxConns)
	if err != nil {
		return nil, err
	}
	runner, err := newRunner(pool, cfg, logger, pgx.ReadCommitted)
	if err != nil {
		pool.Close()
		return nil, err
	}

	return &runtime{cfg: cfg, logger: logger, pool: pool, runner: runner}, nil
}

func newRunner(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger, isolation pgx.TxIsoLevel) (*database.Runner, error) {
	return database.NewRunner(pool, database.Options{
		CleanupTimeout: cfg.CleanupTimeout,
		Isolation:      isolation,
		ObserveCleanup: func(err error) {
			code := "rollback_cleanup_failed"
			if errors.Is(err, context.DeadlineExceeded) {
				code = "rollback_cleanup_deadline"
			}
			logger.Error("database_cleanup", "code", code)
		},
	})
}

// prepare registers in r whatever it opens. After an error the caller closes r.
func (r *runtime) prepare(startup context.Context, owner ownerInputs) error {
	if err := r.prepareWorker(startup); err != nil {
		return err
	}
	r.handler = r.healthHandler()
	if r.cfg.APIMode == config.OwnerQuery {
		if err := r.prepareOwnerAPI(startup, owner); err != nil {
			return err
		}
	}

	return startup.Err()
}

// prepareWorker prepares the selected Worker mode. Config.Validate admits one at most.
func (r *runtime) prepareWorker(startup context.Context) (err error) {
	cfg := r.cfg
	switch {
	case cfg.RawRecovery != nil:
		r.rawRecovery, err = prepareRawRecoveryWorker(startup, r.pool, r.runner, *cfg.RawRecovery)
	case cfg.BookDeletion != nil:
		r.deletion, err = prepareBookDeletionLoop(startup, r.pool, r.runner, *cfg.BookDeletion)
	case cfg.AccountDeletion != nil:
		r.deletion, err = prepareAccountDeletionLoop(startup, r.pool, r.runner, *cfg.AccountDeletion)
	case cfg.SessionDeletion != nil:
		r.deletion, err = prepareSessionDeletionLoop(startup, r.pool, r.runner, *cfg.SessionDeletion)
	case cfg.RawArtifactDelete != nil:
		r.deletion, err = prepareRawArtifactDeletionLoop(startup, r.pool, r.runner, *cfg.RawArtifactDelete)
	case cfg.Normalization != nil:
		r.jobs, err = prepareNormalizationWorker(startup, r.pool, r.runner, *cfg.Normalization, cfg.DrainTimeout)
	case cfg.Analysis != nil:
		r.jobs, err = prepareAnalysisWorker(startup, r.pool, r.runner, *cfg.Analysis, cfg.DrainTimeout, r.logger)
	}

	return err
}

func (r *runtime) prepareOwnerAPI(startup context.Context, owner ownerInputs) error {
	if owner.analysisReadEnabled {
		snapshot, err := newRunner(r.pool, r.cfg, r.logger, pgx.RepeatableRead)
		if err != nil {
			return err
		}
		owner.analysis.snapshot = snapshot
	}

	routes, err := r.openOwnerRoutes(startup, owner)
	if err != nil {
		if cause := startup.Err(); cause != nil {
			return cause
		}
		return errOwnerRuntime
	}
	r.handler = probesBefore(r.handler, routes)
	r.tlsConfig = owner.tls
	r.maxConnections = owner.maxConnections

	return nil
}

// openOwnerRoutes puts each selected grant route in front of the handler opened before it.
func (r *runtime) openOwnerRoutes(startup context.Context, owner ownerInputs) (http.Handler, error) {
	handler, closeOwner, err := newOwnerRuntimeHTTP(startup, r.pool, r.runner, owner.ownerRuntime, owner.pins,
		owner.analysis, r.logger)
	if err != nil {
		return nil, err
	}
	r.ownerClose = closeOwner

	if owner.artifactGrantsEnabled {
		var closeGrants func() error
		handler, closeGrants, err = prepareArtifactGrantRoute(startup, r.pool, r.runner, owner.artifactGrants, handler)
		if err != nil {
			return nil, err
		}
		r.closeBeforeOwner(func() { _ = closeGrants() })
	}
	if owner.analysisGrantsEnabled {
		var closeInputGrants func()
		handler, closeInputGrants, err = prepareAnalysisInputGrantRoute(startup, r.pool, r.runner, owner.analysisGrants,
			handler)
		if err != nil {
			return nil, err
		}
		r.closeBeforeOwner(closeInputGrants)
	}

	return handler, nil
}

// closeBeforeOwner makes ownerClose release what was opened last first.
func (r *runtime) closeBeforeOwner(closeLast func()) {
	closeEarlier := r.ownerClose
	r.ownerClose = func() {
		closeLast()
		closeEarlier()
	}
}

// probesBefore keeps the probes free of the owner API's admission.
func probesBefore(health, routes http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if (request.Method == http.MethodGet || request.Method == http.MethodHead) &&
			(request.URL.Path == "/livez" || request.URL.Path == "/readyz") && request.URL.RawPath == "" {
			health.ServeHTTP(w, request)
			return
		}
		routes.ServeHTTP(w, request)
	})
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
