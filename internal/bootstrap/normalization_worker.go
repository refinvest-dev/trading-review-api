package bootstrap

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/platform/config"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
)

func prepareNormalizationWorker(
	ctx context.Context, pool *pgxpool.Pool, runner *database.Runner, settings config.NormalizationWorker,
	drain time.Duration,
) (*jobWorker, error) {
	roots, err := readDeletionComputeRoots(settings.ComputeCAFile)
	if err != nil {
		return nil, err
	}
	key, err := readImportUploadKey(settings.KeyFile, settings.KeyVersion)
	if err != nil {
		return nil, err
	}
	secret, err := readSecretFile(settings.GrantSecretFile)
	if err != nil {
		return nil, err
	}
	defer clear(secret)

	w := &jobWorker{name: "normalization", drain: drain}
	prepared := false
	defer func() {
		if !prepared {
			w.close()
		}
	}()
	add := func(name string, timeout time.Duration, tick func(context.Context) (bool, error), close func()) {
		w.jobs = append(w.jobs, &workerJob{name: name, tick: tick, timeout: timeout, interval: settings.Interval})
		w.closes = append(w.closes, close)
	}
	credential := func(context.Context) (string, error) { return settings.ComputeKey, nil }

	grants, err := normalization.NewGrants(pool, runner, normalization.GrantOptions{
		Root: settings.RawRoot, StorageID: settings.StorageID, MaxConcurrent: 1, UnwrapDEK: key.unwrap,
		TokenSecret: secret, BaseURL: settings.GrantBaseURL, RequestTimeout: settings.RequestTimeout,
	})
	if err != nil {
		return nil, err
	}
	w.closes = append(w.closes, func() { _ = grants.Close() })

	dispatch, closeDispatch, err := normalization.NewDispatcher(pool, runner, normalization.DispatchOptions{
		Grants: grants.Issue, ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_dispatch", settings.Lease, dispatch, closeDispatch)
	poll, closePoll, err := normalization.NewPoller(pool, runner, normalization.PollOptions{
		Grants: grants.Issue, ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease, Interval: settings.PollInterval,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_poll", settings.Lease, poll, closePoll)
	receive, closeReceive, err := normalization.NewReceiver(pool, runner, normalization.ResultOptions{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.ResultLease, WorkspaceRoot: settings.WorkspaceRoot,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_result", settings.ResultLease, receive, closeReceive)
	acknowledge, closeAcknowledge, err := normalization.NewAcknowledger(pool, normalization.AckOptions{
		ComputeOrigin: settings.ComputeOrigin, ComputeRootCAs: roots, Credential: credential,
		RequestTimeout: settings.RequestTimeout, Lease: settings.Lease,
	})
	if err != nil {
		return nil, err
	}
	add("normalization_ack", settings.Lease, acknowledge, closeAcknowledge)
	cleanup, closeCleanup, err := normalization.NewCleaner(pool, settings.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	add("normalization_cleanup", settings.Lease, cleanup, closeCleanup)

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared = true
	return w, nil
}
