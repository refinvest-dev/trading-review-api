package deletion

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const run = "00000000-0000-0000-0000-000000000301"
const match = `{"coreNormalizationRunId":"` + run + `","coreImportSessionId":"101",
"sourceDeletionGeneration":2,"deletionRequestId":"9223372036854775805","deletionGeneration":1,
"state":"ABSENT","verifiedAbsentAt":"2026-12-07T15:04:05Z","retryAfterSeconds":null}`

func TestReceiptRequiresExactIdentityAndState(t *testing.T) {
	expected := requestBody{SessionID: "101", SourceGeneration: 2, RequestID: "9223372036854775805", Generation: 1}
	result, err := decode([]byte(match), run, expected)
	if err != nil || !result.VerifiedAbsentAt.Equal(time.Date(2026, 12, 7, 15, 4, 5, 0, time.UTC)) {
		t.Fatalf("valid absence was rejected: %+v, %v", result, err)
	}

	invalid := []struct{ name, from, to string }{
		{"Run", run, "00000000-0000-0000-0000-000000000303"},
		{"Session", `"101"`, `101`},
		{"source generation", `Generation":2`, `Generation":3`},
		{"request ID", `"9223372036854775805"`, `"9223372036854775804"`},
		{"scope generation", `"deletionGeneration":1`, `"deletionGeneration":1.0`},
		{"unrecognized state", "ABSENT", "CANCELLED"},
		{"absence time omitted", `,"verifiedAbsentAt":"2026-12-07T15:04:05Z"`, ""},
		{"absence time malformed", "2026-12-07T15:04:05Z", "yesterday"},
		{"absence with retry", `"retryAfterSeconds":null`, `"retryAfterSeconds":5`},
		{"duplicate field", `"state":"ABSENT"`, `"state":"ABSENT","state":"ABSENT"`},
		{"unknown field", `"state":"ABSENT"`, `"state":"ABSENT","extra":true`},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			changed := strings.Replace(match, tt.from, tt.to, 1)
			if result, err := decode([]byte(changed), run, expected); !errors.Is(err, bookdelete.ErrNormalizationReceipt) || result.Valid() {
				t.Fatalf("invalid receipt was accepted: %+v, %v", result, err)
			}
		})
	}
}

func TestPendingRequiresBoundedWholeSecondsAndNullProof(t *testing.T) {
	expected := requestBody{SessionID: "101", SourceGeneration: 2, RequestID: "9223372036854775805", Generation: 1}
	pending := strings.Replace(match, `"ABSENT","verifiedAbsentAt":"2026-12-07T15:04:05Z","retryAfterSeconds":null`,
		`"PENDING","verifiedAbsentAt":null,"retryAfterSeconds":60`, 1)
	result, err := decode([]byte(pending), run, expected)
	if err != nil || result.RetryAfter != time.Minute || !result.VerifiedAbsentAt.IsZero() {
		t.Fatalf("valid pending reply was rejected: %+v, %v", result, err)
	}
	for _, delay := range []string{"0", "61", "1.5", `"5"`, "null"} {
		changed := strings.Replace(pending, `"retryAfterSeconds":60`, `"retryAfterSeconds":`+delay, 1)
		if _, err := decode([]byte(changed), run, expected); !errors.Is(err, bookdelete.ErrNormalizationReceipt) {
			t.Fatalf("invalid retry delay was accepted: %s", delay)
		}
	}
}
