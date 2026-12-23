package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/normalizationrun"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
)

type fakeStore struct {
	current, available bool
	calls              []string
	code               string
	failure            port.DispatchFailure
}

func (f *fakeStore) LockDispatchScope(context.Context, port.ClaimedDispatch) (bool, error) {
	return f.current, nil
}
func (f *fakeStore) RawAvailable(context.Context, port.ClaimedDispatch, []normalizationrun.ArtifactInput, time.Time) (bool, error) {
	return f.available, nil
}
func (f *fakeStore) note(call, code string) (bool, error) {
	f.calls = append(f.calls, call)
	f.code = code
	return true, nil
}
func (f *fakeStore) MarkSubmitted(_ context.Context, _ port.ClaimedDispatch, job string, _ time.Time) (bool, error) {
	return f.note("submitted", job)
}
func (f *fakeStore) ScheduleRetry(_ context.Context, _ port.ClaimedDispatch, code string, _, _ time.Time) (bool, error) {
	return f.note("retry", code)
}
func (f *fakeStore) Hold(_ context.Context, _ port.ClaimedDispatch, code string, _, _ time.Time) (bool, error) {
	return f.note("hold", code)
}
func (f *fakeStore) MarkObsolete(context.Context, port.ClaimedDispatch, time.Time) (bool, error) {
	return f.note("obsolete", "")
}
func (f *fakeStore) MarkFailed(_ context.Context, _ port.ClaimedDispatch, failure port.DispatchFailure, _ time.Time) (bool, error) {
	f.failure = failure
	return f.note("failed", failure.Code)
}

type fakeDispatch struct {
	claim      port.ClaimedDispatch
	unresolved bool
	paused     bool
}

func (f fakeDispatch) WithDispatchPermit(ctx context.Context, fn func(context.Context) error) (bool, error) {
	if f.paused {
		return false, nil
	}
	return true, fn(ctx)
}
func (f fakeDispatch) ClaimUnsent(context.Context, string, time.Time, time.Time) (port.ClaimedDispatch, bool, error) {
	return f.claim, !f.unresolved, nil
}
func (f fakeDispatch) ClaimUnresolved(context.Context, string, time.Time, time.Time) (port.ClaimedDispatch, bool, error) {
	return f.claim, f.unresolved, nil
}

type submitter func() port.Submission

func (s submitter) Submit(context.Context, port.NormalizationCreate) port.Submission {
	return s()
}

// claimWithoutInput fails verification before any grant, which is enough to drive the outcome rules.
func claimWithoutInput(attempts int) port.ClaimedDispatch {
	return port.ClaimedDispatch{
		AttemptCount: attempts, DispatchPin: normalizationrun.ResultPinV1, RunPin: normalizationrun.ResultPinV1, RunCreatedAt: now,
		RetryPolicyJSON: `{"policyVersion":"V1","maxAttempts":3,"maxElapsedTime":"PT1M","initialDelay":"PT1S","maxDelay":"PT2S","jitter":"NONE"}`,
	}
}

// record drives the outcome rules directly with a given Compute result.
func record(t *testing.T, store *fakeStore, a attempt) {
	t.Helper()
	dispatcher, err := NewDispatcher(dependencies(fakeDispatch{}, store))
	if err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.record(t.Context(), store, a); err != nil {
		t.Fatal(err)
	}
}

func dependencies(queue fakeDispatch, store *fakeStore) DispatcherDependencies {
	return DispatcherDependencies{
		Permit: queue, Queue: queue,
		Record: func(ctx context.Context, fn func(context.Context, port.DispatchStore) error) error {
			return fn(ctx, store)
		},
		Grants: func(context.Context, artifactgrant.IssueCommand) (artifactgrant.Grant, error) {
			return artifactgrant.Grant{}, errors.New("not used")
		},
		Compute:  submitter(func() port.Submission { return port.Submission{} }),
		Lease:    time.Minute,
		Now:      func() time.Time { return now },
		NewNonce: func() (string, error) { return "nonce", nil },
		Jitter:   func() float64 { return 0 },
	}
}

func TestDispatchRecordsEachOutcome(t *testing.T) {
	artifacts := []normalizationrun.ArtifactInput{{ID: 1}}
	result := func(outcome port.SubmitOutcome, code string) port.Submission {
		return port.Submission{Outcome: outcome, Code: code, JobID: "job"}
	}
	for name, tc := range map[string]struct {
		result             port.Submission
		unresolved         bool
		attempts           int
		stale, unavailable bool
		call, code         string
		action             string
		retryable          bool
	}{
		"accepted":                  {result: result(port.SubmitAccepted, ""), attempts: 1, call: "submitted", code: "job"},
		"scope lost":                {result: result(port.SubmitAccepted, ""), attempts: 1, stale: true, call: "obsolete"},
		"lost reply":                {result: result(port.SubmitUnknown, ""), attempts: 1, call: "hold", code: port.CreateOutcomeUnknown},
		"lost reply out of budget":  {result: result(port.SubmitUnknown, ""), attempts: 3, call: "hold", code: port.CreateOutcomeHeld},
		"capacity":                  {result: result(port.SubmitNotStored, ""), attempts: 1, call: "retry", code: domain.TemporaryFailure},
		"capacity resolves unknown": {result: result(port.SubmitNotStored, ""), unresolved: true, attempts: 2, call: "retry", code: domain.TemporaryFailure},
		"capacity out of budget": {result: result(port.SubmitNotStored, ""), attempts: 3, call: "failed",
			code: domain.TemporaryFailure, action: "RETRY", retryable: true},
		"out of budget without raw": {result: result(port.SubmitNotStored, ""), attempts: 3, unavailable: true, call: "failed",
			code: domain.SourceExpired, action: "REUPLOAD_REQUIRED"},
		"rejected": {result: result(port.SubmitRejected, "INTERNAL_AUTHENTICATION_FAILED"), attempts: 1, call: "failed",
			code: domain.InternalError, action: "WAIT_FOR_RECOVERY"},
		"identity conflict": {result: result(port.SubmitRejected, domain.IdentityConflict), attempts: 1, call: "failed",
			code: domain.IdentityConflict, action: "WAIT_FOR_RECOVERY"},
		"rejected replay stays held": {result: result(port.SubmitRejected, "RUN_DELETED"), unresolved: true, attempts: 2,
			call: "hold", code: port.CreateOutcomeUnknown},
		"unsent replay stays held": {result: result(port.SubmitNotSent, ""), unresolved: true, attempts: 2,
			call: "hold", code: port.CreateOutcomeUnknown},
		"unsent": {result: result(port.SubmitNotSent, ""), attempts: 1, call: "retry", code: domain.TemporaryFailure},
		"missing object": {result: result(port.SubmitNotSent, port.SourceArtifactMissing), attempts: 1,
			call: "retry", code: port.SourceArtifactMissing},
		"missing object is never expiry": {result: result(port.SubmitNotSent, port.SourceArtifactMissing), attempts: 3,
			call: "hold", code: port.SourceArtifactHeld},
	} {
		store := &fakeStore{current: !tc.stale, available: !tc.unavailable}
		record(t, store, attempt{claim: claimWithoutInput(tc.attempts), unresolved: tc.unresolved, artifacts: artifacts, result: tc.result})
		if len(store.calls) != 1 || store.calls[0] != tc.call || store.code != tc.code {
			t.Errorf("%s: %v %q", name, store.calls, store.code)
		}
		if tc.call == "failed" && (store.failure.UserAction != tc.action || store.failure.Retryable != tc.retryable) {
			t.Errorf("%s: %+v", name, store.failure)
		}
	}
}

func TestDispatchSendsNothingWhenPausedOrWhenTheStoredInputDoesNotVerify(t *testing.T) {
	for name, paused := range map[string]bool{"paused": true, "unverifiable input": false} {
		store := &fakeStore{current: true}
		queue := fakeDispatch{claim: claimWithoutInput(1), paused: paused}
		deps := dependencies(queue, store)
		deps.Compute = submitter(func() port.Submission {
			t.Fatal(name, "reached Compute")
			return port.Submission{}
		})
		dispatcher, err := NewDispatcher(deps)
		if err != nil {
			t.Fatal(err)
		}
		handled, err := dispatcher.Execute(t.Context())
		if err != nil || handled == paused {
			t.Fatal(name, handled, err)
		}
		if paused && len(store.calls) != 0 {
			t.Fatal("a paused Worker stored", store.calls)
		}
		if !paused && (len(store.calls) != 1 || store.calls[0] != "failed" || store.code != domain.InternalError) {
			t.Fatal(store.calls, store.code)
		}
	}
}
