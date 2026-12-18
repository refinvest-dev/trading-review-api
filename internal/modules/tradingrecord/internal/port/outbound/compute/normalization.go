// Package compute defines the Compute calls the Normalization Worker makes.
package compute

import (
	"context"
	"encoding/json"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
)

// NormalizationCreate is one job creation. Everything except the grants is immutable Run input, so sending it
// again with new grants is the same request to Compute.
type NormalizationCreate struct {
	ComputeKey, DispatchID, RunID                string
	SessionID, DeletionGeneration                int64
	AttemptToken, InputFingerprint               string
	ResultSchemaVersion, ResultHashSpecification string
	RetryPolicyVersion                           string
	Identity, InstrumentTerms, DeliveryPolicy    json.RawMessage
	Grants                                       []artifactgrant.Grant
}

type SubmitOutcome int

const (
	// SubmitUnknown means Compute may or may not hold the job.
	SubmitUnknown SubmitOutcome = iota
	SubmitAccepted
	// SubmitNoCapacity means Compute answered that it stored no job or idempotency record.
	SubmitNoCapacity
	// SubmitNotSent means this process never sent the request.
	SubmitNotSent
	// SubmitRejected means Compute or the reply checks refused this exact request.
	SubmitRejected
)

type Submission struct {
	Outcome     SubmitOutcome
	JobID, Code string
	RetryAfter  time.Duration
}

type NormalizationSubmitter interface {
	Submit(context.Context, NormalizationCreate) Submission
}
