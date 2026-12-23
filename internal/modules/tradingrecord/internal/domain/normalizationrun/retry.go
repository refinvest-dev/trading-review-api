package normalizationrun

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"time"
)

var isoDurationPattern = regexp.MustCompile(`^PT(?:([0-9]+)H)?(?:([0-9]+)M)?(?:([0-9]+(?:\.[0-9]{1,9})?)S)?$`)

// ParseRetryPolicy reads the policy pinned on a Run. Current settings never replace it.
func ParseRetryPolicy(text string) (RetryPolicy, error) {
	var wire struct {
		PolicyVersion  string `json:"policyVersion"`
		MaxAttempts    int    `json:"maxAttempts"`
		MaxElapsedTime string `json:"maxElapsedTime"`
		InitialDelay   string `json:"initialDelay"`
		MaxDelay       string `json:"maxDelay"`
		Jitter         string `json:"jitter"`
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&wire) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return RetryPolicy{}, ErrInvalidValue
	}
	elapsed, ok1 := parseISODuration(wire.MaxElapsedTime)
	initial, ok2 := parseISODuration(wire.InitialDelay)
	maximum, ok3 := parseISODuration(wire.MaxDelay)
	if !ok1 || !ok2 || !ok3 || wire.PolicyVersion == "" || wire.MaxAttempts < 1 || initial <= 0 || maximum < initial ||
		elapsed <= 0 || (wire.Jitter != "NONE" && wire.Jitter != "FULL_JITTER") {
		return RetryPolicy{}, ErrInvalidValue
	}
	return RetryPolicy{Version: wire.PolicyVersion, MaxAttempts: wire.MaxAttempts, MaxElapsed: elapsed,
		InitialDelay: initial, MaxDelay: maximum, Jitter: wire.Jitter}, nil
}

func parseISODuration(text string) (time.Duration, bool) {
	parts := isoDurationPattern.FindStringSubmatch(text)
	if parts == nil || text == "PT" {
		return 0, false
	}
	var total float64
	for i, unit := range []time.Duration{time.Hour, time.Minute, time.Second} {
		if parts[i+1] == "" {
			continue
		}
		value, err := strconv.ParseFloat(parts[i+1], 64)
		if err != nil {
			return 0, false
		}
		total += value * float64(unit)
	}
	// A year is far beyond any policy and keeps the sum inside time.Duration.
	if total > float64(365*24*time.Hour) {
		return 0, false
	}
	return time.Duration(total), true
}

// NextAttempt returns when the next try may start. It reports false once the attempt count or elapsed budget
// is spent. jitter is a factor in [0,1) and applies only to FULL_JITTER; retryAfter is a lower bound.
func (p RetryPolicy) NextAttempt(count int, createdAt, now time.Time, retryAfter time.Duration, jitter float64) (time.Time, bool) {
	if count >= p.MaxAttempts || now.Sub(createdAt) >= p.MaxElapsed {
		return time.Time{}, false
	}
	delay := p.InitialDelay
	for range min(max(count-1, 0), 20) {
		if delay >= p.MaxDelay {
			break
		}
		delay *= 2
	}
	delay = min(delay, p.MaxDelay)
	if p.Jitter == "FULL_JITTER" {
		delay = time.Duration(float64(delay) * jitter)
	}
	next := now.Add(max(delay, retryAfter, 0))
	if next.After(createdAt.Add(p.MaxElapsed)) {
		return time.Time{}, false
	}
	return next, true
}
