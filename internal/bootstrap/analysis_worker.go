package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The event and codes an operator alert is raised from. ADR-105 leaves a held create to a person, and no run
// ID, path or reply of Compute is logged with them.
const (
	analysisAlert       = "analysis_operator_required"
	alertCreateHeld     = "create_held"
	alertAccessRefused  = "compute_access_refused"
	alertDispatchDefect = "dispatch_defect"
)

// prepareAnalysisWorker composes preparation and submission, each driven by its own loops, and the upkeep of
// temporary input files and held creates. It polls no job and publishes no result.
func prepareAnalysisWorker(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.AnalysisWorker,
	drain time.Duration, logger *slog.Logger,
) (*jobWorker, error) {
	roots, err := readDeletionComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return nil, err
	}

	w := &jobWorker{name: "analysis", drain: drain}
	composed := false
	defer func() {
		if !composed {
			w.close()
		}
	}()

	preparation, closePreparation, err := NewAnalysisPreparation(pool, runner, AnalysisPreparationSettings{
		Root: settings.InputRoot, WorkspaceRoot: settings.WorkspaceRoot, KeyFile: settings.KeyFile,
		KeyVersion: settings.KeyVersion, MaxBytes: settings.MaxInputBytes,
		MaxConcurrent: settings.PrepareConcurrency,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, closePreparation)

	// This process only issues grants. The API process redeems them.
	grants, err := NewAnalysisInputGrants(pool, runner, AnalysisInputGrantSettings{
		Root: settings.InputRoot, KeyFile: settings.KeyFile, KeyVersion: settings.KeyVersion,
		SecretFile: settings.GrantSecretFile, BaseURL: settings.GrantBaseURL, MaxConcurrent: 1,
		DownloadTimeout: settings.RequestTimeout,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, grants.Close)

	stages, err := NewAnalysisSubmission(pool, runner, preparation, grants, AnalysisSubmissionSettings{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots,
		Credential:     func(context.Context) (string, error) { return settings.ComputeKey, nil },
		RequestTimeout: settings.RequestTimeout, PrepareLease: settings.PrepareLease,
		SubmitLease: settings.SubmitLease, MaxPayloadBytes: settings.MaxPayloadBytes,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, stages.Close)

	for range settings.PrepareConcurrency {
		w.jobs = append(w.jobs, &workerJob{
			name: "analysis_prepare", tick: alertingTick(stages.Prepare, logger),
			timeout: settings.PrepareLease, interval: settings.Interval,
		})
	}
	for range settings.SubmitConcurrency {
		w.jobs = append(w.jobs, &workerJob{
			name: "analysis_submit", tick: alertingTick(stages.Submit, logger),
			timeout: settings.SubmitLease, interval: settings.Interval,
		})
	}
	w.jobs = append(w.jobs, &workerJob{
		name: "analysis_upkeep", tick: analysisUpkeep(preparation.SweepTemporaries, stages.CountHeld, logger),
		timeout: settings.PrepareLease, interval: settings.SweepInterval, retry: settings.Interval,
	})

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	composed = true
	return w, nil
}

// alertingTick raises the reason a person is needed. The outcome is already stored, so the tick succeeded and
// the Worker goes on with other Runs.
func alertingTick(tick contract.Tick, logger *slog.Logger) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		handled, err := tick(ctx)
		if !errors.Is(err, contract.ErrNeedsOperator) {
			return handled, err
		}

		code := alertDispatchDefect
		switch {
		case errors.Is(err, contract.ErrCreateHeld):
			code = alertCreateHeld
		case errors.Is(err, contract.ErrAccessRefused):
			code = alertAccessRefused
		}
		logger.Error(analysisAlert, "code", code)

		return handled, nil
	}
}

// analysisUpkeep removes the temporary input files a crash left (D8) and repeats the alert of held creates, so
// that the alert does not depend on the one tick, or process, that held a Run.
func analysisUpkeep(
	sweep func(context.Context) (int, error), countHeld contract.CountHeld, logger *slog.Logger,
) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		removed, sweepErr := sweep(ctx)
		if removed > 0 {
			logger.Info("analysis_temporaries_removed", "files", removed)
		}
		held, countErr := countHeld(ctx)
		if held > 0 {
			logger.Error(analysisAlert, "code", alertCreateHeld, "runs", held)
		}

		return false, errors.Join(sweepErr, countErr)
	}
}
