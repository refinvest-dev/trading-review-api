package domain

import (
	"errors"
	"strconv"
	"time"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

// The two things an acknowledgement says, and why a result was discarded.
const (
	DispositionPersisted = "PERSISTED"
	DispositionDiscarded = "DISCARDED_STALE"

	staleDeleted = "DELETED_GENERATION"
	staleAttempt = "STALE_ATTEMPT"

	// deletedGeneration is the execution fence of a Run that a deletion blocks (ADR-105 C1).
	deletedGeneration int64 = 1

	// The widths of the columns that keep an acknowledgement.
	maxJobID        = 160
	maxAttemptToken = 128
)

// ErrUnacknowledgeable is a terminal result that Compute could not match with one of its own.
var ErrUnacknowledgeable = errors.New("terminal result cannot be acknowledged")

// Terminal names one terminal result as the descriptor of its job did.
type Terminal struct {
	RunID              int64
	JobID              string
	PayloadID          string
	PayloadSHA256      string
	ResultHash         string
	AttemptToken       string
	DeletionGeneration int64
	ExpiresAt          time.Time
}

// Terminal is the identity of a descriptor that was judged to be of the Run.
func (d Descriptor) Terminal(runID int64) Terminal {
	return Terminal{
		RunID: runID, JobID: d.JobID, PayloadID: d.PayloadID, PayloadSHA256: d.PayloadSHA256,
		ResultHash: d.ResultHash, AttemptToken: d.AttemptToken, DeletionGeneration: d.DeletionGeneration,
		ExpiresAt: d.ExpiresAt.UTC().Truncate(time.Microsecond),
	}
}

// Acknowledgement is what Compute is told about a result. Every send repeats Key and Body exactly: Compute
// compares a repetition with the first one it accepted.
type Acknowledgement struct {
	RunID        int64
	JobID        string
	AttemptToken string
	Disposition  string
	Key          string
	Body         string
	ExpiresAt    time.Time
}

// Persisted acknowledges a result published at the given time.
func (t Terminal) Persisted(at time.Time) (Acknowledgement, error) {
	return t.acknowledge(DispositionPersisted, map[string]any{"persistedAt": timestamp(at)})
}

// Deleted acknowledges a result discarded because a deletion blocks its Run.
func (t Terminal) Deleted(at time.Time) (Acknowledgement, error) {
	if t.DeletionGeneration >= deletedGeneration {
		return Acknowledgement{}, ErrUnacknowledgeable
	}

	return t.acknowledge(DispositionDiscarded, map[string]any{
		"discardedAt": timestamp(at), "staleReason": staleDeleted, "currentDeletionGeneration": number(deletedGeneration),
	})
}

// Superseded acknowledges a result discarded because another attempt than its own is the current one.
func (t Terminal) Superseded(currentToken string, at time.Time) (Acknowledgement, error) {
	if currentToken == "" || currentToken == t.AttemptToken {
		return Acknowledgement{}, ErrUnacknowledgeable
	}

	return t.acknowledge(DispositionDiscarded, map[string]any{
		"discardedAt": timestamp(at), "staleReason": staleAttempt, "currentAttemptToken": currentToken,
	})
}

func (t Terminal) acknowledge(disposition string, body map[string]any) (Acknowledgement, error) {
	if t.RunID <= 0 || t.JobID == "" || len(t.JobID) > maxJobID || t.PayloadID == "" || t.AttemptToken == "" ||
		len(t.AttemptToken) > maxAttemptToken || !analysis.IsSHA256(t.PayloadSHA256) ||
		!analysis.IsSHA256(t.ResultHash) || t.DeletionGeneration < 0 || t.ExpiresAt.IsZero() {
		return Acknowledgement{}, ErrUnacknowledgeable
	}

	runID := strconv.FormatInt(t.RunID, 10)
	body["coreAnalysisRunId"] = runID
	body["payloadId"] = t.PayloadID
	body["payloadSha256"] = t.PayloadSHA256
	body["terminalResultHash"] = t.ResultHash
	body["attemptToken"] = t.AttemptToken
	body["deletionGeneration"] = number(t.DeletionGeneration)
	body["disposition"] = disposition
	raw, err := canonicaljson.Marshal(body)
	if err != nil {
		return Acknowledgement{}, ErrUnacknowledgeable
	}
	key, err := canonicaljson.Hash([]any{runID, t.JobID, t.PayloadID, t.AttemptToken, disposition})
	if err != nil {
		return Acknowledgement{}, ErrUnacknowledgeable
	}

	return Acknowledgement{
		RunID: t.RunID, JobID: t.JobID, AttemptToken: t.AttemptToken, Disposition: disposition,
		Key: "analysis-result-ack-" + key, Body: string(raw), ExpiresAt: t.ExpiresAt,
	}, nil
}

func timestamp(at time.Time) string {
	return at.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}
