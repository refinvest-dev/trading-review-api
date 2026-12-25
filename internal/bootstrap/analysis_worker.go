package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	publicationcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/publication"
	submissioncontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/submission"
	trackingcontract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/tracking"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

// The event and codes an operator alert is raised from. ADR-105 leaves a held create to a person, and no run
// ID, path or reply of Compute is logged with them.
const (
	analysisAlert        = "analysis_operator_required"
	alertCreateHeld      = "create_held"
	alertAccessRefused   = "compute_access_refused"
	alertDispatchDefect  = "dispatch_defect"
	alertPollHeld        = "poll_held"
	alertAcknowledgement = "acknowledgement_not_taken"
)

// analysisTick is the shape the ticks of every analysis stage share.
type analysisTick = func(context.Context) (handled bool, err error)

// operatorAlert is the code logged for a reason that a tick returns once its outcome is stored.
type operatorAlert struct {
	reason error
	code   string
}

// The first match is logged. A reason without a code of its own is a defect.
var (
	submissionAlerts = []operatorAlert{
		{submissioncontract.ErrCreateHeld, alertCreateHeld},
		{submissioncontract.ErrAccessRefused, alertAccessRefused},
		{submissioncontract.ErrNeedsOperator, alertDispatchDefect},
	}
	trackingAlerts = []operatorAlert{
		{trackingcontract.ErrPollHeld, alertPollHeld},
		{trackingcontract.ErrAccessRefused, alertAccessRefused},
		{trackingcontract.ErrNeedsOperator, alertDispatchDefect},
	}
	publicationAlerts = []operatorAlert{
		{publicationcontract.ErrHeld, alertPollHeld},
		{publicationcontract.ErrAccessRefused, alertAccessRefused},
		{publicationcontract.ErrAcknowledgement, alertAcknowledgement},
		{publicationcontract.ErrNeedsOperator, alertDispatchDefect},
	}
)

// heldRuns counts the Runs that wait for a person for one reason.
type heldRuns struct {
	code  string
	count func(context.Context) (int, error)
}

// prepareAnalysisWorker composes the stages that take a Run from its admission to a published and acknowledged result,
// each driven by its own loops, and the upkeep of temporary input files and held Runs.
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

	credential := func(context.Context) (string, error) { return settings.ComputeKey, nil }
	submission, err := NewAnalysisSubmission(pool, runner, preparation, grants, AnalysisSubmissionSettings{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, PrepareLease: settings.PrepareLease,
		SubmitLease: settings.SubmitLease, MaxPayloadBytes: settings.MaxPayloadBytes,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, submission.Close)

	tracking, err := NewAnalysisTracking(pool, runner, preparation, grants, AnalysisTrackingSettings{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, PollLease: settings.PollLease, PollInterval: settings.PollInterval,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, tracking.Close)

	results, closeResults, err := NewAnalysisPublication(pool, runner, AnalysisPublicationSettings{
		WorkspaceRoot: settings.WorkspaceRoot,
		SnowflakeNode: settings.SnowflakeNode, SnowflakeTimeout: settings.RequestTimeout,
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, TransferTimeout: settings.TransferTimeout, Lease: settings.ResultLease,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, closeResults)

	add := func(name string, lease time.Duration, tick analysisTick, alerts []operatorAlert) {
		w.jobs = append(w.jobs, &workerJob{
			name: name, tick: alertingTick(tick, alerts, logger), timeout: lease, interval: settings.Interval,
		})
	}
	for range settings.PrepareConcurrency {
		add("analysis_prepare", settings.PrepareLease, submission.Prepare, submissionAlerts)
	}
	for range settings.SubmitConcurrency {
		add("analysis_submit", settings.SubmitLease, submission.Submit, submissionAlerts)
	}
	add("analysis_poll", settings.PollLease, tracking.Poll, trackingAlerts)
	add("analysis_cancel", settings.PollLease, tracking.Cancel, trackingAlerts)
	add("analysis_receive", settings.ResultLease, results.Receive, publicationAlerts)
	add("analysis_publish", publication.ShortLease, results.Publish, publicationAlerts)
	add("analysis_acknowledge", publication.ShortLease, results.Acknowledge, publicationAlerts)
	w.jobs = append(w.jobs, &workerJob{
		name: "analysis_upkeep", tick: analysisUpkeep(preparation.SweepTemporaries, []heldRuns{
			{alertCreateHeld, submission.CountHeld}, {alertPollHeld, tracking.CountHeld},
		}, logger),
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
func alertingTick(tick analysisTick, alerts []operatorAlert, logger *slog.Logger) analysisTick {
	return func(ctx context.Context) (bool, error) {
		handled, err := tick(ctx)
		for _, alert := range alerts {
			if errors.Is(err, alert.reason) {
				logger.Error(analysisAlert, "code", alert.code)

				return handled, nil
			}
		}

		return handled, err
	}
}

// analysisUpkeep removes the temporary input files a crash left (D8) and repeats the alerts of held Runs, so
// that an alert does not depend on the one tick, or process, that held a Run.
func analysisUpkeep(sweep func(context.Context) (int, error), held []heldRuns, logger *slog.Logger) analysisTick {
	return func(ctx context.Context) (bool, error) {
		removed, err := sweep(ctx)
		if removed > 0 {
			logger.Info("analysis_temporaries_removed", "files", removed)
		}
		for _, h := range held {
			runs, countErr := h.count(ctx)
			if runs > 0 {
				logger.Error(analysisAlert, "code", h.code, "runs", runs)
			}
			err = errors.Join(err, countErr)
		}

		return false, err
	}
}
