package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

var (
	ErrDispatchInput       = errors.New("invalid Normalization dispatch settings")
	ErrDispatchUnavailable = errors.New("normalization dispatch is unavailable")
)

// RunDispatchRecording runs fn in one transaction and reports success only after commit.
type RunDispatchRecording func(context.Context, func(context.Context, port.DispatchStore) error) error

type DispatcherDependencies struct {
	Permit   port.DispatchPermit
	Queue    port.DispatchQueue
	Record   RunDispatchRecording
	Grants   artifactgrant.Issue
	Compute  port.NormalizationSubmitter
	Lease    time.Duration
	Now      func() time.Time
	NewNonce func() (string, error)
	// Jitter returns a factor in [0,1).
	Jitter func() float64
}

type Dispatcher struct{ deps DispatcherDependencies }

func NewDispatcher(deps DispatcherDependencies) (*Dispatcher, error) {
	if deps.Permit == nil || deps.Queue == nil || deps.Record == nil || deps.Grants == nil || deps.Compute == nil ||
		deps.Lease <= 0 || deps.Now == nil || deps.NewNonce == nil || deps.Jitter == nil {
		return nil, ErrDispatchInput
	}
	return &Dispatcher{deps: deps}, nil
}

// Execute submits or reconciles at most one dispatch and reports whether it claimed one.
func (d *Dispatcher) Execute(ctx context.Context) (bool, error) {
	handled := false
	_, err := d.deps.Permit.WithDispatchPermit(ctx, func(ctx context.Context) error {
		var err error
		handled, err = d.dispatchOne(ctx)
		return err
	})
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return handled, cause
		}
		return handled, ErrDispatchUnavailable
	}
	return handled, nil
}

// attempt is one claim and what happened to its create.
type attempt struct {
	claim port.ClaimedDispatch
	// unresolved means an earlier create of this dispatch may already have reached Compute.
	unresolved bool
	artifacts  []normalizationrun.ArtifactInput
	result     port.Submission
}

func (d *Dispatcher) dispatchOne(ctx context.Context) (bool, error) {
	attempt, found, err := d.claim(ctx)
	if err != nil || !found {
		return false, err
	}
	attempt.result, attempt.artifacts = d.submit(ctx, attempt.claim)
	// A stopping process leaves the claim; its lease ends and the same identity is reconciled.
	if err := ctx.Err(); err != nil {
		return true, err
	}

	return true, d.deps.Record(ctx, func(ctx context.Context, store port.DispatchStore) error {
		return d.record(ctx, store, attempt)
	})
}

// claim prefers an unresolved create, so a steady flow of new work cannot starve reconciliation.
func (d *Dispatcher) claim(ctx context.Context) (attempt, bool, error) {
	nonce, err := d.deps.NewNonce()
	if err != nil {
		return attempt{}, false, err
	}
	now := d.deps.Now()
	until := now.Add(d.deps.Lease)

	claim, found, err := d.deps.Queue.ClaimUnresolved(ctx, nonce, now, until)
	if err != nil || found {
		return attempt{claim: claim, unresolved: true}, found, err
	}
	claim, found, err = d.deps.Queue.ClaimUnsent(ctx, nonce, now, until)
	return attempt{claim: claim}, found, err
}

// submit builds the create from immutable Run values and fresh grants. No transaction is open.
func (d *Dispatcher) submit(ctx context.Context, claim port.ClaimedDispatch) (port.Submission, []normalizationrun.ArtifactInput) {
	if claim.DispatchPin != claim.RunPin {
		return refused(domain.PinMismatch), nil
	}
	if !claim.RunPin.Supported() {
		return refused(domain.SchemaUnsupported), nil
	}
	artifacts, err := normalizationrun.VerifySubmission(normalizationrun.StoredRun{
		BookID: claim.BookID, SessionID: claim.SessionID, InputFingerprint: claim.InputFingerprint,
		InputJSON: claim.InputJSON, IdentityJSON: claim.IdentityJSON, InstrumentTermsJSON: claim.InstrumentTermsJSON,
	})
	if err != nil {
		return refused(domain.ContractInvalid), nil
	}

	grants := make([]artifactgrant.Grant, 0, len(artifacts))
	for _, pinned := range artifacts {
		grant, err := d.deps.Grants(ctx, grantCommand(claim, pinned))
		switch {
		case errors.Is(err, artifactgrant.ErrSourceExpired):
			return refused(domain.SourceExpired), artifacts
		case errors.Is(err, artifactgrant.ErrIdentityConflict):
			return refused(domain.IdentityConflict), artifacts
		case errors.Is(err, artifactgrant.ErrSourceMissing):
			return port.Submission{Outcome: port.SubmitNotSent, Code: port.SourceArtifactMissing}, artifacts
		case err != nil:
			return port.Submission{Outcome: port.SubmitNotSent}, artifacts
		}
		grants = append(grants, grant)
	}

	return d.deps.Compute.Submit(ctx, port.NormalizationCreate{
		ComputeKey: claim.ComputeKey, DispatchID: claim.DispatchID, RunID: claim.RunID, SessionID: claim.SessionID,
		DeletionGeneration: claim.Generation, AttemptToken: claim.AttemptToken, InputFingerprint: claim.InputFingerprint,
		ResultSchemaVersion: claim.RunPin.SchemaVersion, ResultHashSpecification: claim.RunPin.HashSpecificationVersion,
		RetryPolicyVersion: claim.RetryPolicyVersion, Identity: json.RawMessage(claim.IdentityJSON),
		InstrumentTerms: json.RawMessage(claim.InstrumentTermsJSON),
		DeliveryPolicy:  json.RawMessage(claim.DeliveryPolicyJSON), Grants: grants,
	}), artifacts
}

func refused(code string) port.Submission {
	return port.Submission{Outcome: port.SubmitRejected, Code: code}
}

// record stores the outcome after checking the current scope. A claim that lost its lease changes nothing.
func (d *Dispatcher) record(ctx context.Context, store port.DispatchStore, a attempt) error {
	current, err := store.LockDispatchScope(ctx, a.claim)
	if err != nil {
		return err
	}
	now := d.deps.Now()
	if !current {
		_, err = store.MarkObsolete(ctx, a.claim, now)
		return err
	}

	switch a.result.Outcome {
	case port.SubmitAccepted:
		_, err = store.MarkSubmitted(ctx, a.claim, a.result.JobID, now)
		return err
	case port.SubmitNotStored:
		return d.retry(ctx, store, a, domain.TemporaryFailure, a.result.RetryAfter, now)
	}

	// Only an acceptance or a proof of no record resolves an earlier create. Everything else stays held.
	if a.unresolved || a.result.Outcome == port.SubmitUnknown {
		return d.holdUnknown(ctx, store, a, now)
	}
	if a.result.Outcome == port.SubmitRejected {
		return d.fail(ctx, store, a, safeCode(a.result.Code), now)
	}
	if a.result.Code == port.SourceArtifactMissing {
		return d.awaitSource(ctx, store, a, now)
	}
	return d.retry(ctx, store, a, domain.TemporaryFailure, 0, now)
}

func (d *Dispatcher) nextAttempt(a attempt, retryAfter time.Duration, now time.Time) (time.Time, bool) {
	policy, err := normalizationrun.ParseRetryPolicy(a.claim.RetryPolicyJSON)
	if err != nil {
		return time.Time{}, false
	}
	return policy.NextAttempt(a.claim.AttemptCount, a.claim.RunCreatedAt, now, retryAfter, d.deps.Jitter())
}

func (d *Dispatcher) retry(ctx context.Context, store port.DispatchStore, a attempt, code string,
	retryAfter time.Duration, now time.Time,
) error {
	next, ok := d.nextAttempt(a, retryAfter, now)
	if !ok {
		return d.fail(ctx, store, a, domain.TemporaryFailure, now)
	}
	_, err := store.ScheduleRetry(ctx, a.claim, code, next, now)
	return err
}

// holdUnknown never ends the Run: an unresolved create is not evidence of failure.
func (d *Dispatcher) holdUnknown(ctx context.Context, store port.DispatchStore, a attempt, now time.Time) error {
	code := port.CreateOutcomeUnknown
	next, ok := d.nextAttempt(a, 0, now)
	if !ok {
		code, next = port.CreateOutcomeHeld, now
	}
	_, err := store.Hold(ctx, a.claim, code, next, now)
	return err
}

// awaitSource keeps a missing object apart from expiry, also after the retry budget is spent.
func (d *Dispatcher) awaitSource(ctx context.Context, store port.DispatchStore, a attempt, now time.Time) error {
	next, ok := d.nextAttempt(a, 0, now)
	if !ok {
		_, err := store.Hold(ctx, a.claim, port.SourceArtifactHeld, now, now)
		return err
	}
	_, err := store.ScheduleRetry(ctx, a.claim, port.SourceArtifactMissing, next, now)
	return err
}

func (d *Dispatcher) fail(ctx context.Context, store port.DispatchStore, a attempt, code string, now time.Time) error {
	return failRun(ctx, store, a.claim, a.artifacts, code, now)
}

// failureStore is what ending a Run as failed needs.
type failureStore interface {
	RawAvailable(context.Context, port.ClaimedDispatch, []normalizationrun.ArtifactInput, time.Time) (bool, error)
	MarkFailed(context.Context, port.ClaimedDispatch, port.DispatchFailure, time.Time) (bool, error)
}

// failRun maps the code to the Session failure the same way Core does.
func failRun(ctx context.Context, store failureStore, claim port.ClaimedDispatch, artifacts []normalizationrun.ArtifactInput,
	code string, now time.Time,
) error {
	available := false
	if len(artifacts) != 0 {
		var err error
		if available, err = store.RawAvailable(ctx, claim, artifacts, now); err != nil {
			return err
		}
		if !available && code == domain.TemporaryFailure {
			code = domain.SourceExpired
		}
	}

	failure := port.DispatchFailure{Code: code, UserAction: "WAIT_FOR_RECOVERY"}
	switch code {
	case domain.SourceExpired:
		failure.UserAction = "REUPLOAD_REQUIRED"
	case domain.TemporaryFailure:
		failure.UserAction, failure.Retryable = "RETRY", available
	}
	_, err := store.MarkFailed(ctx, claim, failure, now)
	return err
}

// safeCode limits a code taken from a reply to the ones a Session may show.
func safeCode(code string) string {
	switch code {
	case domain.SourceExpired, domain.IdentityConflict, domain.SchemaUnsupported, domain.PinMismatch:
		return code
	}
	return domain.InternalError
}

func grantCommand(claim port.ClaimedDispatch, pinned normalizationrun.ArtifactInput) artifactgrant.IssueCommand {
	return artifactgrant.IssueCommand{
		DispatchID: claim.DispatchID, SessionID: claim.SessionID, AttemptToken: claim.AttemptToken,
		DeletionGeneration: claim.Generation,
		Artifact: artifactgrant.Artifact{ID: pinned.ID, Role: pinned.Role, SHA256: pinned.SHA256,
			ByteSize: pinned.ContentLength, ContentType: pinned.MediaType},
	}
}
