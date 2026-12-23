package normalizationrun

import (
	"testing"
	"time"
)

func TestParseRetryPolicyReadsWhatAdmissionWrites(t *testing.T) {
	policy := RetryPolicy{Version: "V1", MaxAttempts: 5, MaxElapsed: 90 * time.Minute, InitialDelay: 2 * time.Second,
		MaxDelay: time.Minute, Jitter: "FULL_JITTER"}
	text, err := policy.json()
	if err != nil {
		t.Fatal(err)
	}
	if parsed, err := ParseRetryPolicy(text); err != nil || parsed != policy {
		t.Fatal(parsed, err)
	}

	fraction := `{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"PT1M","initialDelay":"PT0.5S","maxDelay":"PT1S","jitter":"NONE"}`
	if parsed, err := ParseRetryPolicy(fraction); err != nil || parsed.InitialDelay != 500*time.Millisecond {
		t.Fatal(parsed, err)
	}

	for _, bad := range []string{
		``, `{}`,
		`{"policyVersion":"V1","maxAttempts":0,"maxElapsedTime":"PT1M","initialDelay":"PT1S","maxDelay":"PT1S","jitter":"NONE"}`,
		`{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"PT","initialDelay":"PT1S","maxDelay":"PT1S","jitter":"NONE"}`,
		`{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"P1D","initialDelay":"PT1S","maxDelay":"PT1S","jitter":"NONE"}`,
		`{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"PT1M","initialDelay":"PT2S","maxDelay":"PT1S","jitter":"NONE"}`,
		`{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"PT1M","initialDelay":"PT1S","maxDelay":"PT1S","jitter":"X"}`,
		`{"policyVersion":"V1","maxAttempts":1,"maxElapsedTime":"PT99999999H","initialDelay":"PT1S","maxDelay":"PT1S","jitter":"NONE"}`,
		fraction + `{}`,
	} {
		if _, err := ParseRetryPolicy(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestNextAttemptStaysInsideBothBudgets(t *testing.T) {
	policy := RetryPolicy{Version: "V1", MaxAttempts: 4, MaxElapsed: time.Minute, InitialDelay: 2 * time.Second,
		MaxDelay: 5 * time.Second, Jitter: "NONE"}
	created := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

	for count, want := range map[int]time.Duration{1: 2 * time.Second, 2: 4 * time.Second, 3: 5 * time.Second} {
		if next, ok := policy.NextAttempt(count, created, created, 0, 0); !ok || next.Sub(created) != want {
			t.Errorf("attempt %d: %v %v", count, next.Sub(created), ok)
		}
	}
	if next, ok := policy.NextAttempt(1, created, created, 30*time.Second, 0); !ok || next.Sub(created) != 30*time.Second {
		t.Error("Retry-After is not a lower bound", next, ok)
	}

	policy.Jitter = "FULL_JITTER"
	if next, ok := policy.NextAttempt(2, created, created, 0, 0.5); !ok || next.Sub(created) != 2*time.Second {
		t.Error("jitter", next, ok)
	}

	for name, refused := range map[string]func() (time.Time, bool){
		"attempts spent": func() (time.Time, bool) { return policy.NextAttempt(4, created, created, 0, 0) },
		"elapsed spent":  func() (time.Time, bool) { return policy.NextAttempt(1, created, created.Add(time.Minute), 0, 0) },
		"delay past end": func() (time.Time, bool) { return policy.NextAttempt(1, created, created, 2*time.Minute, 0) },
	} {
		if _, ok := refused(); ok {
			t.Error(name)
		}
	}
}
