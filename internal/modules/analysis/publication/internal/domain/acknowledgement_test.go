package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func terminal() Terminal {
	return Terminal{
		RunID: 9007199254740993, JobID: "job", PayloadID: "payload", PayloadSHA256: strings.Repeat("a", 64),
		ResultHash: strings.Repeat("b", 64), AttemptToken: "attempt-2", ExpiresAt: time.Unix(1_800_000_000, 0),
	}
}

var acknowledgedAt = time.Date(2026, 12, 25, 1, 2, 3, 456789999, time.FixedZone("", 9*3600))

// The bodies are those of AcknowledgeTradingAnalyticsPersistedRequest and AcknowledgeTradingAnalyticsDiscardedRequest.
func TestAcknowledgementBodies(t *testing.T) {
	const shared = `"attemptToken":"attempt-2","coreAnalysisRunId":"9007199254740993",`
	hashes := `"payloadId":"payload","payloadSha256":"` + strings.Repeat("a", 64) + `",`
	hash := `"terminalResultHash":"` + strings.Repeat("b", 64) + `"}`
	keys := map[string]string{}
	for name, tc := range map[string]struct {
		build func() (Acknowledgement, error)
		body  string
	}{
		"persisted": {func() (Acknowledgement, error) { return terminal().Persisted(acknowledgedAt) },
			`{` + shared + `"deletionGeneration":0,"disposition":"PERSISTED",` + hashes +
				`"persistedAt":"2026-12-24T16:02:03.456789Z",` + hash},
		"deleted": {func() (Acknowledgement, error) { return terminal().Deleted(acknowledgedAt) },
			`{"attemptToken":"attempt-2","coreAnalysisRunId":"9007199254740993","currentDeletionGeneration":1,` +
				`"deletionGeneration":0,"discardedAt":"2026-12-24T16:02:03.456789Z","disposition":"DISCARDED_STALE",` +
				hashes + `"staleReason":"DELETED_GENERATION",` + hash},
		"superseded": {func() (Acknowledgement, error) { return terminal().Superseded("attempt-3", acknowledgedAt) },
			`{"attemptToken":"attempt-2","coreAnalysisRunId":"9007199254740993","currentAttemptToken":"attempt-3",` +
				`"deletionGeneration":0,"discardedAt":"2026-12-24T16:02:03.456789Z","disposition":"DISCARDED_STALE",` +
				hashes + `"staleReason":"STALE_ATTEMPT",` + hash},
	} {
		ack, err := tc.build()
		if err != nil || ack.Body != tc.body {
			t.Errorf("%s = %s, %v\nwant %s", name, ack.Body, err, tc.body)
		}
		again, _ := tc.build()
		// Compute takes keys of at most 128 characters.
		if again != ack || len(ack.Key) > 128 || ack.RunID != 9007199254740993 || ack.AttemptToken != "attempt-2" {
			t.Errorf("%s: %+v, repeated %+v", name, ack, again)
		}
		keys[ack.Disposition] = ack.Key
	}
	if len(keys) != 2 || keys[DispositionPersisted] == keys[DispositionDiscarded] {
		t.Error("keys", keys)
	}
}

func TestAcknowledgementNeedsAResultComputeCanMatch(t *testing.T) {
	for name, change := range map[string]func(*Terminal){
		"run":               func(r *Terminal) { r.RunID = 0 },
		"job":               func(r *Terminal) { r.JobID = "" },
		"long job":          func(r *Terminal) { r.JobID = strings.Repeat("j", 161) },
		"payload":           func(r *Terminal) { r.PayloadID = "" },
		"payload hash":      func(r *Terminal) { r.PayloadSHA256 = "A" },
		"result hash":       func(r *Terminal) { r.ResultHash = "" },
		"attempt token":     func(r *Terminal) { r.AttemptToken = "" },
		"long token":        func(r *Terminal) { r.AttemptToken = strings.Repeat("t", 129) },
		"negative":          func(r *Terminal) { r.DeletionGeneration = -1 },
		"without an expiry": func(r *Terminal) { r.ExpiresAt = time.Time{} },
	} {
		result := terminal()
		change(&result)
		if _, err := result.Persisted(acknowledgedAt); !errors.Is(err, ErrUnacknowledgeable) {
			t.Error(name, err)
		}
	}

	later := terminal()
	later.DeletionGeneration = 1
	if _, err := later.Deleted(acknowledgedAt); !errors.Is(err, ErrUnacknowledgeable) {
		t.Error("a result of the deleted generation is not stale", err)
	}
	for _, token := range []string{"", "attempt-2"} {
		if _, err := terminal().Superseded(token, acknowledgedAt); !errors.Is(err, ErrUnacknowledgeable) {
			t.Error("superseded by", token, err)
		}
	}
}
