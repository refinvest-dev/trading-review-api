package normalization

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	domain "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalization"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

var (
	ErrPollInput       = errors.New("invalid Normalization poll settings")
	ErrPollUnavailable = errors.New("normalization poll is unavailable")
)

// RunPollRecording runs fn in one transaction and reports success only after commit.
type RunPollRecording func(context.Context, func(context.Context, persistence.PollStore) error) error

type PollerDependencies struct {
	Queue   persistence.PollQueue
	Record  RunPollRecording
	Grants  artifactgrant.Issue
	Compute compute.NormalizationPoller
	Lease   time.Duration
	// Interval is the wait between two successful polls of one job.
	Interval time.Duration
	Now      func() time.Time
	// NewID returns a new UUID for claims, attempt tokens, dispatches and update keys.
	NewID func() (string, error)
	// Jitter returns a factor in [0,1).
	Jitter func() float64
}

type Poller struct{ deps PollerDependencies }

func NewPoller(deps PollerDependencies) (*Poller, error) {
	if deps.Queue == nil || deps.Record == nil || deps.Grants == nil || deps.Compute == nil || deps.Lease <= 0 ||
		deps.Interval <= 0 || deps.Now == nil || deps.NewID == nil || deps.Jitter == nil {
		return nil, ErrPollInput
	}
	return &Poller{deps: deps}, nil
}

// Execute polls at most one submitted job and reports whether it claimed one.
func (p *Poller) Execute(ctx context.Context) (bool, error) {
	handled, err := p.pollOne(ctx)
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return handled, cause
		}
		return handled, ErrPollUnavailable
	}
	return handled, nil
}

// polled is one claim with the verified input of its Run.
type polled struct {
	claim     persistence.ClaimedPoll
	artifacts []domain.ArtifactInput
	versions  domain.VersionSet
}

// apply stores one decision. It runs after the scope check, under the parent locks.
type apply func(context.Context, persistence.PollStore, time.Time) error

func (p *Poller) pollOne(ctx context.Context) (bool, error) {
	nonce, err := p.deps.NewID()
	if err != nil {
		return false, err
	}
	now := p.deps.Now()
	claim, found, err := p.deps.Queue.ClaimSubmitted(ctx, nonce, now, now.Add(p.deps.Lease))
	if err != nil || !found {
		return false, err
	}

	run, ok := verify(claim)
	if !ok {
		return true, p.record(ctx, run, p.fail(run, domain.InternalError))
	}
	job := p.deps.Compute.Status(ctx, compute.StatusQuery{
		JobID: claim.JobID, DispatchID: claim.DispatchID, RunID: claim.RunID,
		ResultSchemaVersion: claim.RunPin.SchemaVersion, ResultHashSpecification: claim.RunPin.HashSpecificationVersion,
	})
	// A stopping process leaves the claim; its lease ends and the job is polled again.
	if err := ctx.Err(); err != nil {
		return true, err
	}
	return true, p.follow(ctx, run, job)
}

func verify(claim persistence.ClaimedPoll) (polled, bool) {
	run := polled{claim: claim}
	artifacts, err := domain.VerifySubmission(domain.StoredRun{
		BookID: claim.BookID, SessionID: claim.SessionID, InputFingerprint: claim.InputFingerprint,
		InputJSON: claim.InputJSON, IdentityJSON: claim.IdentityJSON, InstrumentTermsJSON: claim.InstrumentTermsJSON,
	})
	if err != nil {
		return run, false
	}
	run.artifacts = artifacts
	run.versions, err = domain.ReadVersionSet(claim.IdentityJSON)
	return run, err == nil
}

// follow turns one status reply into the next step of the Run.
func (p *Poller) follow(ctx context.Context, run polled, job compute.Job) error {
	claim := run.claim
	switch {
	case job.Outcome == compute.StatusUnavailable:
		return p.record(ctx, run, p.countFailure(run))
	case job.Outcome == compute.StatusRefused:
		return p.record(ctx, run, p.fail(run, safeCode(job.Code)))
	case job.DeletionGeneration != claim.Generation || job.InputSetHash != claim.InputFingerprint ||
		!run.versions.Matches(job.HashSpecification, job.TargetVersionSet):
		return p.record(ctx, run, p.fail(run, domain.InternalError))
	case claim.DispatchPin != claim.RunPin:
		return p.record(ctx, run, p.fail(run, domain.PinMismatch))
	}

	switch job.State {
	case compute.JobPending, compute.JobRunning:
		return p.followLive(ctx, run, job)
	case compute.JobCompleted:
		if job.AttemptToken != claim.AttemptToken {
			return p.record(ctx, run, p.awaitCurrentAttempt(run))
		}
		return p.record(ctx, run, func(ctx context.Context, store persistence.PollStore, now time.Time) error {
			_, err := store.MarkResultReady(ctx, claim, now)
			return err
		})
	case compute.JobFailed, compute.JobCancelled:
		// A retry token that never reached Compute leaves the job ending under the previous one.
		if job.AttemptToken != claim.AttemptToken && job.AttemptToken != claim.PreviousAttemptToken {
			return p.record(ctx, run, p.awaitCurrentAttempt(run))
		}
		return p.record(ctx, run, p.endJob(run, job.FailureCode))
	}
	return p.record(ctx, run, p.fail(run, domain.InternalError))
}

func (p *Poller) followLive(ctx context.Context, run polled, job compute.Job) error {
	switch job.GrantAction {
	case compute.NoGrantAction:
		return p.record(ctx, run, p.keepPolling(run))
	case compute.ReplaceQueuedGrants:
		// Queued grants are replaced for the token Compute already holds.
		if job.AttemptToken != run.claim.AttemptToken {
			return p.record(ctx, run, p.fail(run, domain.InternalError))
		}
		return p.replaceGrants(ctx, run, job)
	case compute.StartRetryAttempt:
		return p.replaceGrants(ctx, run, job)
	}
	return p.record(ctx, run, p.fail(run, domain.InternalError))
}

// replaceGrants stores the next token first, issues both grants outside any transaction and sends one update.
// The next status shows whether Compute applied it.
func (p *Poller) replaceGrants(ctx context.Context, run polled, job compute.Job) error {
	ready, err := p.prepareAttempt(ctx, &run, job)
	if err != nil || !ready {
		return err
	}
	claim := run.claim

	grants := make([]artifactgrant.Grant, 0, len(run.artifacts))
	for _, pinned := range run.artifacts {
		grant, err := p.deps.Grants(ctx, grantCommand(claim.ClaimedDispatch, pinned))
		switch {
		case errors.Is(err, artifactgrant.ErrSourceExpired):
			return p.record(ctx, run, p.fail(run, domain.SourceExpired))
		case errors.Is(err, artifactgrant.ErrIdentityConflict):
			return p.record(ctx, run, p.fail(run, domain.IdentityConflict))
		case err != nil:
			// A missing object or a temporary failure waits; Compute's deadline bounds the wait.
			return p.record(ctx, run, p.keepPolling(run))
		}
		grants = append(grants, grant)
	}

	key, err := p.deps.NewID()
	if err != nil {
		return err
	}
	outcome := p.deps.Compute.UpdateGrants(ctx, compute.GrantUpdate{
		JobID: claim.JobID, UpdateKey: key, Mode: job.GrantAction, ExpectedGrantRevision: job.GrantRevision,
		ExpectedAttemptToken: job.AttemptToken, NextAttemptToken: claim.AttemptToken,
		InputFingerprint: claim.InputFingerprint, VersionSetHash: run.versions.Hash,
		DeletionGeneration: claim.Generation, Grants: grants,
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	if outcome == compute.UpdateRefused {
		return p.record(ctx, run, p.fail(run, domain.InternalError))
	}
	return p.record(ctx, run, p.keepPolling(run))
}

// prepareAttempt checks that an update is still allowed and stores a new token for a retry attempt. It reports
// false when the claim was already settled.
func (p *Poller) prepareAttempt(ctx context.Context, run *polled, job compute.Job) (bool, error) {
	ready := false
	next := run.claim.AttemptToken
	err := p.record(ctx, *run, func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		// Compute decides the deadline; its next status ends the job.
		if !job.GrantDeadline.IsZero() && !now.Before(job.GrantDeadline) {
			return p.keepPolling(*run)(ctx, store, now)
		}
		// The Run's time budget fixes how long its grants may be renewed.
		policy, err := domain.ParseRetryPolicy(run.claim.RetryPolicyJSON)
		if err != nil || now.Sub(run.claim.RunCreatedAt) >= policy.MaxElapsed {
			return p.fail(*run, domain.TemporaryFailure)(ctx, store, now)
		}
		// An equal token means this retry attempt was not stored yet.
		if job.GrantAction != compute.StartRetryAttempt || job.AttemptToken != run.claim.AttemptToken {
			ready = true
			return nil
		}
		if run.claim.CurrentAttempt >= policy.MaxAttempts {
			return p.fail(*run, domain.TemporaryFailure)(ctx, store, now)
		}
		if next, err = p.deps.NewID(); err != nil {
			return err
		}
		ready, err = store.AdvanceAttempt(ctx, run.claim, next, now)
		return err
	})
	if err != nil {
		return false, err
	}
	run.claim.AttemptToken = next
	return ready, nil
}

// record checks the current scope and applies one decision. A claim that lost its lease changes nothing.
func (p *Poller) record(ctx context.Context, run polled, decision apply) error {
	return p.deps.Record(ctx, func(ctx context.Context, store persistence.PollStore) error {
		current, err := store.LockDispatchScope(ctx, run.claim.ClaimedDispatch)
		if err != nil {
			return err
		}
		now := p.deps.Now()
		if !current {
			_, err = store.MarkObsolete(ctx, run.claim.ClaimedDispatch, now)
			return err
		}
		return decision(ctx, store, now)
	})
}

func (p *Poller) keepPolling(run polled) apply {
	return func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		_, err := store.KeepPolling(ctx, run.claim, now.Add(p.deps.Interval), now)
		return err
	}
}

// awaitCurrentAttempt ignores a result of another attempt until the Run's time budget is spent.
func (p *Poller) awaitCurrentAttempt(run polled) apply {
	return func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		policy, err := domain.ParseRetryPolicy(run.claim.RetryPolicyJSON)
		if err != nil || now.Sub(run.claim.RunCreatedAt) >= policy.MaxElapsed {
			return p.fail(run, domain.TemporaryFailure)(ctx, store, now)
		}
		return p.keepPolling(run)(ctx, store, now)
	}
}

func (p *Poller) countFailure(run polled) apply {
	return func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		next, ok := p.nextAttempt(run.claim, run.claim.PollFailureCount+1, now)
		if !ok {
			return p.fail(run, domain.TemporaryFailure)(ctx, store, now)
		}
		_, err := store.RecordPollFailure(ctx, run.claim, domain.TemporaryFailure, next, now)
		return err
	}
}

func (p *Poller) nextAttempt(claim persistence.ClaimedPoll, count int, now time.Time) (time.Time, bool) {
	policy, err := domain.ParseRetryPolicy(claim.RetryPolicyJSON)
	if err != nil {
		return time.Time{}, false
	}
	return policy.NextAttempt(count, claim.RunCreatedAt, now, 0, p.deps.Jitter())
}

// endJob maps a terminal Compute failure to a new job, a rejection or a failed Run.
func (p *Poller) endJob(run polled, code string) apply {
	return func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		switch domain.ClassifyJobFailure(code) {
		case domain.JobSourceRejected:
			_, err := store.MarkRejected(ctx, run.claim.ClaimedDispatch, code, now)
			return err
		case domain.JobRetryable:
			return p.retryJob(ctx, store, run, code, now)
		case domain.JobOperational:
			return p.fail(run, code)(ctx, store, now)
		}
		return p.fail(run, domain.InternalError)(ctx, store, now)
	}
}

// retryJob creates the next dispatch and compute key; the failed job is never revived.
func (p *Poller) retryJob(ctx context.Context, store persistence.PollStore, run polled, code string, now time.Time) error {
	next, ok := p.nextAttempt(run.claim, run.claim.CurrentAttempt, now)
	if !ok {
		return p.fail(run, domain.TemporaryFailure)(ctx, store, now)
	}
	dispatch, err := p.deps.NewID()
	if err != nil {
		return err
	}
	token, err := p.deps.NewID()
	if err != nil {
		return err
	}
	key, err := domain.ComputeKey(run.claim.RunID, run.claim.LogicalKey, token, run.versions.Hash, run.claim.Generation)
	if err != nil {
		return p.fail(run, domain.InternalError)(ctx, store, now)
	}
	_, err = store.RetryJob(ctx, run.claim, persistence.JobRetry{
		DispatchID: dispatch, ComputeKey: key, AttemptToken: token, Code: code, NextAttemptAt: next,
	}, now)
	return err
}

func (p *Poller) fail(run polled, code string) apply {
	return func(ctx context.Context, store persistence.PollStore, now time.Time) error {
		return failRun(ctx, store, run.claim.ClaimedDispatch, run.artifacts, code, now)
	}
}
