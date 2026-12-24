package domain_test

import (
	"testing"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
)

func TestConclude(t *testing.T) {
	for name, tc := range map[string]struct {
		observed domain.Observation
		want     domain.Ending
	}{
		"public code": {
			domain.Observation{Status: domain.Failed, FailureCode: "RETRY_EXHAUSTED"},
			domain.Ending{Code: "RETRY_EXHAUSTED"},
		},
		"retryability is Compute's": {
			domain.Observation{Status: domain.Failed, FailureCode: "TEMPORARY_DEPENDENCY_FAILURE", FailureRetryable: true},
			domain.Ending{Code: "TEMPORARY_DEPENDENCY_FAILURE", Retryable: true},
		},
		"attempt failure code": {
			domain.Observation{Status: domain.Failed, FailureCode: "INPUT_STREAM_ABORTED", FailureRetryable: true},
			domain.Ending{Code: "INTERNAL_ERROR", Defect: true},
		},
		"cancelled": {
			domain.Observation{Status: domain.Cancelled},
			domain.Ending{Code: "INTERNAL_ERROR", Defect: true},
		},
	} {
		if got := domain.Conclude(tc.observed); got != tc.want {
			t.Errorf("%s = %+v, want %+v", name, got, tc.want)
		}
	}
}

// D13-4: what a status of a job that has not ended asks for.
func TestNextGrant(t *testing.T) {
	for name, tc := range map[string]struct {
		status               domain.Status
		retry, failed        bool
		unconfirmed, expired bool
		want                 domain.GrantMode
	}{
		"queued with valid grants":      {status: domain.Pending},
		"queued with expired grants":    {status: domain.Pending, expired: true, want: domain.ReplaceQueuedGrants},
		"an unconfirmed replacement":    {status: domain.Pending, unconfirmed: true, want: domain.ReplaceQueuedGrants},
		"a failed attempt":              {status: domain.Pending, retry: true, failed: true, want: domain.StartRetryAttempt},
		"a failed attempt, old grants":  {status: domain.Pending, retry: true, failed: true, expired: true, want: domain.StartRetryAttempt},
		"a failure that is not retried": {status: domain.Pending, failed: true, expired: true},
		"a retry without a failure":     {status: domain.Pending, retry: true, expired: true},
		"running":                       {status: domain.Running, expired: true, unconfirmed: true},
		"completed":                     {status: domain.Completed, expired: true},
		"failed":                        {status: domain.Failed, retry: true, failed: true},
		"cancelled":                     {status: domain.Cancelled, expired: true},
	} {
		observation := domain.Observation{Status: tc.status, RetryAvailable: tc.retry, AttemptFailed: tc.failed}
		if got := domain.NextGrant(observation, tc.unconfirmed, tc.expired); got != tc.want {
			t.Error(name, got, tc.want)
		}
	}
}
