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
