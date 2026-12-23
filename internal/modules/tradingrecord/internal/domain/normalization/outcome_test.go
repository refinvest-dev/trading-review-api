package normalization

import "testing"

func TestClassifyJobFailure(t *testing.T) {
	for code, want := range map[string]JobFailureKind{
		"ARTIFACT_REFERENCE_EXPIRED": JobRetryable, "GRANT_REFRESH_DEADLINE_EXCEEDED": JobRetryable,
		"TEMPORARY_DEPENDENCY_FAILURE": JobRetryable, "FILE_FORMAT_INVALID": JobSourceRejected,
		"RECORD_CONFLICT": JobSourceRejected, "SOURCE_ARTIFACT_EXPIRED": JobOperational,
		"RESULT_HASH_MISMATCH": JobOperational, "": JobUnknown, "NEW_CODE": JobUnknown,
	} {
		if got := ClassifyJobFailure(code); got != want {
			t.Errorf("%q = %v, want %v", code, got, want)
		}
	}
}
