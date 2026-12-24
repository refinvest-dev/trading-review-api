// Package domain judges a status answer of an Analytics job against what is stored for it and says what the job
// asks for next (D13-3, D13-4 and D13-7).
package domain

import (
	"strconv"
	"time"

	analysis "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
)

// Status is the state Compute reports for a job.
type Status string

const (
	Pending   Status = "PENDING"
	Running   Status = "RUNNING"
	Completed Status = "COMPLETED"
	Failed    Status = "FAILED"
	Cancelled Status = "CANCELLED"
)

// Terminal reports that the job will not change any more.
func (s Status) Terminal() bool { return s == Completed || s == Failed || s == Cancelled }

// LiveDeletionGeneration is the execution fence of a Run that no deletion blocks (ADR-105 C1).
const LiveDeletionGeneration int64 = 0

const (
	jobKind      = "ANALYTICS"
	codeInternal = "INTERNAL_ERROR"
)

// Delivery is the result delivery policy of a job.
type Delivery struct {
	PolicyVersion   string
	TransportMode   string
	MaxPayloadBytes int64
}

// Observation is one well formed status answer.
type Observation struct {
	JobID                  string
	LogicalJobID           string
	RunID                  string
	Kind                   string
	Status                 Status
	Attempt                int
	AttemptToken           string
	DeletionGeneration     int64
	GrantRevision          int64
	ExpectedInputHash      string
	InputHashSpecification string
	ConfigHash             string
	VersionSet             []byte
	RetryPolicyVersion     string
	Delivery               Delivery
	RetryCutoffAt          time.Time
	// RetryAvailable and AttemptFailed are of a pending job whose last attempt failed and can be tried again.
	RetryAvailable bool
	AttemptFailed  bool

	// PayloadID and ResultHash are of a completed job only.
	PayloadID  string
	ResultHash string
	// FailureCode and FailureRetryable are of a failed job only.
	FailureCode      string
	FailureRetryable bool
}

// Stored is what an answer about a Run's job has to agree with.
type Stored struct {
	RunID              int64
	JobID              string
	ExpectedInputHash  string
	ConfigHash         string
	VersionSetHash     string
	RetryPolicyVersion string
	MaxPayloadBytes    int64

	// ConfirmedToken is the attempt Compute last told of and IssuingToken the one grants are issued for. They
	// differ only while a retry that was sent is not confirmed.
	ConfirmedToken string
	IssuingToken   string
	Attempt        int
	GrantRevision  int64
	// RetryCutoffAt is zero until an answer carried it.
	RetryCutoffAt time.Time
}

// Judgement is what an answer may be used for.
type Judgement int

const (
	// Current describes the job now.
	Current Judgement = iota + 1
	// Late is older than what was already stored, so it says nothing.
	Late
	// Mismatch is an answer that this create cannot have produced: a defect of Go or of Compute.
	Mismatch
)

// Judge compares every pinned value before it looks at how far the job has come, and the attempt token last: an
// older answer may carry the token of an earlier attempt.
func (s Stored) Judge(o Observation) Judgement {
	runID := strconv.FormatInt(s.RunID, 10)
	if o.JobID != s.JobID || o.LogicalJobID != runID || o.RunID != runID || o.Kind != jobKind ||
		o.ExpectedInputHash != s.ExpectedInputHash || o.InputHashSpecification != analysis.InputHashSpecification ||
		o.ConfigHash != s.ConfigHash || !s.sameVersionSet(o.VersionSet) ||
		o.RetryPolicyVersion != s.RetryPolicyVersion ||
		o.Delivery != (Delivery{PolicyVersion: analysis.ResultDeliveryPolicy,
			TransportMode: analysis.ResultTransportMode, MaxPayloadBytes: s.MaxPayloadBytes}) ||
		o.DeletionGeneration != LiveDeletionGeneration ||
		// Stored times have microseconds.
		!s.RetryCutoffAt.IsZero() && !o.RetryCutoffAt.Truncate(time.Microsecond).Equal(s.RetryCutoffAt) {
		return Mismatch
	}
	if o.Attempt < s.Attempt || o.GrantRevision < s.GrantRevision {
		return Late
	}
	if o.AttemptToken != s.ConfirmedToken && o.AttemptToken != s.IssuingToken {
		return Mismatch
	}

	return Current
}

// sameVersionSet compares the content, not the text: Compute does not keep the bytes of what it was sent.
func (s Stored) sameVersionSet(raw []byte) bool {
	set, err := analysis.ParseVersionSet(raw)
	if err != nil || set.DeclaredHash() != s.VersionSetHash {
		return false
	}
	computed, err := set.ComputedHash()

	return err == nil && computed == s.VersionSetHash
}

// GrantMode is what a grant update asks of a job (D13-5).
type GrantMode string

const (
	// ReplaceQueuedGrants gives a job that has not been claimed new grants for the same attempt.
	ReplaceQueuedGrants GrantMode = "REPLACE_QUEUED_GRANTS"
	// StartRetryAttempt starts the next attempt of a job whose last one failed.
	StartRetryAttempt GrantMode = "START_RETRY_ATTEMPT"
)

// NextGrant is the update a job asks for, or empty when there is nothing to send (D13-4). unconfirmed is a sent
// replacement the job does not show, and expired is that the last issued grants ran out. The attempts and the
// cutoff are not counted here: Compute keeps them and ends a job that has none left.
func NextGrant(o Observation, unconfirmed, expired bool) GrantMode {
	switch {
	case o.Status != Pending || o.RetryAvailable != o.AttemptFailed:
		return ""
	case o.RetryAvailable:
		return StartRetryAttempt
	case unconfirmed || expired:
		return ReplaceQueuedGrants
	default:
		return ""
	}
}

// Ending is how a Run closes for a job that ended without completing.
type Ending struct {
	Code      string
	Retryable bool
	// Defect asks an operator to look into it.
	Defect bool
}

// Conclude maps a FAILED or CANCELLED job (D13-7). Compute's public failure codes keep their name and their
// retryability. Anything else, and a cancellation that no deletion asked for, is an internal failure.
func Conclude(o Observation) Ending {
	if o.Status == Failed && analysis.IsPublicFailureCode(o.FailureCode) {
		return Ending{Code: o.FailureCode, Retryable: o.FailureRetryable}
	}

	return Ending{Code: codeInternal, Defect: true}
}

// InternalFailure is how a Run closes when an answer about its job cannot be its job's.
func InternalFailure() Ending { return Ending{Code: codeInternal, Defect: true} }
