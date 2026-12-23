package normalizationrun

import (
	"strconv"
	"strings"
	"time"
)

// RetryPolicy is the ADR-065 policy pinned on a Run at admission. It is a startup-validated value,
// never read per request. Durations are whole seconds so they have an exact ISO-8601 form.
type RetryPolicy struct {
	Version                            string
	MaxAttempts                        int
	MaxElapsed, InitialDelay, MaxDelay time.Duration
	Jitter                             string
}

func (p RetryPolicy) Validate() error {
	if strings.TrimSpace(p.Version) == "" || p.MaxAttempts < 1 || p.MaxElapsed <= 0 || p.InitialDelay <= 0 ||
		p.MaxDelay < p.InitialDelay || (p.Jitter != "NONE" && p.Jitter != "FULL_JITTER") ||
		!wholeSeconds(p.MaxElapsed) || !wholeSeconds(p.InitialDelay) || !wholeSeconds(p.MaxDelay) {
		return ErrInvalidValue
	}
	if _, err := canonical(p.Version); err != nil {
		return ErrInvalidValue
	}
	return nil
}

// DeliveryPolicy is the ADR-067 single-resource result transport policy; the mode and encodings are fixed.
type DeliveryPolicy struct{ MaxAcceptedPayloadBytes int64 }

func (p DeliveryPolicy) Validate() error {
	if p.MaxAcceptedPayloadBytes <= 0 {
		return ErrInvalidValue
	}
	return nil
}

func (p RetryPolicy) json() (string, error) {
	text, err := canonical(map[string]any{
		"policyVersion":  p.Version,
		"maxAttempts":    int64(p.MaxAttempts),
		"maxElapsedTime": isoDuration(p.MaxElapsed),
		"initialDelay":   isoDuration(p.InitialDelay),
		"maxDelay":       isoDuration(p.MaxDelay),
		"jitter":         p.Jitter,
	})
	return string(text), err
}

func (p DeliveryPolicy) json() (string, error) {
	text, err := canonical(map[string]any{
		"policyVersion":            "RESULT_DELIVERY_V1",
		"mode":                     "SINGLE_RESOURCE",
		"maxAcceptedPayloadBytes":  p.MaxAcceptedPayloadBytes,
		"acceptedContentEncodings": []any{"identity"},
	})
	return string(text), err
}

func wholeSeconds(d time.Duration) bool { return d%time.Second == 0 }

// isoDuration formats like java.time.Duration.toString for whole seconds (PT30M, PT1H30M, PT2S).
func isoDuration(d time.Duration) string {
	total := int64(d / time.Second)
	hours, minutes, seconds := total/3600, total%3600/60, total%60
	out := "PT"
	if hours != 0 {
		out += strconv.FormatInt(hours, 10) + "H"
	}
	if minutes != 0 {
		out += strconv.FormatInt(minutes, 10) + "M"
	}
	if seconds != 0 || out == "PT" {
		out += strconv.FormatInt(seconds, 10) + "S"
	}
	return out
}
