package compute

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	track "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

// maxPayloadIDBytes is the width of the column that stores the payload.
const maxPayloadIDBytes = 160

// Status asks once. An answer that proves nothing is Unavailable.
func (c *Client) Status(ctx context.Context, jobID string) port.Reply {
	reply := port.Reply{Outcome: port.Unavailable}
	c.call(ctx, http.MethodGet, jobID, "", "", nil, func(response *http.Response) {
		reply = classifyStatus(response)
	})
	if reply.Outcome == port.NotFound {
		reply.Outcome = c.missing(ctx, jobID)
	}

	return reply
}

// classifyStatus follows D13-6.
func classifyStatus(response *http.Response) port.Reply {
	switch response.StatusCode {
	case http.StatusOK:
		return answered(response)
	case http.StatusNotFound:
		return port.Reply{Outcome: notFound(response)}
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed:
		return port.Reply{Outcome: port.Refused}
	case http.StatusConflict:
		return port.Reply{Outcome: port.Conflict}
	default:
		return port.Reply{Outcome: port.Unavailable}
	}
}

type delivery struct {
	PolicyVersion   string `json:"policyVersion"`
	TransportMode   string `json:"transportMode"`
	MaxPayloadBytes int64  `json:"maxPayloadBytes"`
}

type failure struct {
	Code      string `json:"code"`
	Retryable *bool  `json:"retryable"`
}

// status is TradingAnalyticsJobStatusResponse, as far as this service reads it.
type status struct {
	JobID                  string          `json:"jobId"`
	LogicalJobID           string          `json:"coreLogicalJobId"`
	RunID                  string          `json:"coreAnalysisRunId"`
	Kind                   string          `json:"kind"`
	Status                 track.Status    `json:"status"`
	Attempt                int             `json:"attempt"`
	AttemptToken           string          `json:"attemptToken"`
	DeletionGeneration     *int64          `json:"deletionGeneration"`
	GrantRevision          *int64          `json:"grantRevision"`
	ExpectedInputHash      string          `json:"expectedInputHash"`
	InputHashSpecification string          `json:"inputHashSpecificationVersion"`
	ConfigHash             string          `json:"analysisConfigHash"`
	VersionSet             json.RawMessage `json:"targetVersionSet"`
	RetryPolicyVersion     string          `json:"retryPolicyVersion"`
	ResultDeliveryPolicy   *delivery       `json:"resultDeliveryPolicy"`
	RetryCutoffAt          time.Time       `json:"retryCutoffAt"`
	RetryAvailable         *bool           `json:"retryAvailable"`
	LastAttemptFailure     *failure        `json:"lastAttemptFailure"`
	TerminalPayloadID      string          `json:"terminalPayloadId"`
	ResultHash             string          `json:"resultHash"`
	Failure                *failure        `json:"failure"`
}

// answered takes a 200 only when it has what its status requires. Whether it agrees with the job is judged
// later.
func answered(response *http.Response) port.Reply {
	var reply status
	if !decode(response, &reply) || !reply.complete() {
		return port.Reply{Outcome: port.Unavailable}
	}

	observation := track.Observation{
		JobID: reply.JobID, LogicalJobID: reply.LogicalJobID, RunID: reply.RunID, Kind: reply.Kind,
		Status: reply.Status, Attempt: reply.Attempt, AttemptToken: reply.AttemptToken,
		DeletionGeneration: *reply.DeletionGeneration, GrantRevision: *reply.GrantRevision,
		ExpectedInputHash: reply.ExpectedInputHash, InputHashSpecification: reply.InputHashSpecification,
		ConfigHash: reply.ConfigHash, VersionSet: reply.VersionSet, RetryPolicyVersion: reply.RetryPolicyVersion,
		Delivery: track.Delivery{
			PolicyVersion:   reply.ResultDeliveryPolicy.PolicyVersion,
			TransportMode:   reply.ResultDeliveryPolicy.TransportMode,
			MaxPayloadBytes: reply.ResultDeliveryPolicy.MaxPayloadBytes,
		},
		RetryCutoffAt:  reply.RetryCutoffAt.UTC(),
		RetryAvailable: *reply.RetryAvailable,
		AttemptFailed:  reply.LastAttemptFailure != nil,
	}
	switch reply.Status {
	case track.Completed:
		observation.PayloadID, observation.ResultHash = reply.TerminalPayloadID, reply.ResultHash
	case track.Failed:
		observation.FailureCode, observation.FailureRetryable = reply.Failure.Code, *reply.Failure.Retryable
	}

	return port.Reply{Outcome: port.Answered, Observation: observation}
}

func (s status) complete() bool {
	if s.JobID == "" || s.LogicalJobID == "" || s.RunID == "" || s.Kind == "" || s.Attempt < 1 ||
		s.Attempt > maxAttempts || s.AttemptToken == "" || s.DeletionGeneration == nil || *s.DeletionGeneration < 0 ||
		s.GrantRevision == nil || *s.GrantRevision < 0 || s.ExpectedInputHash == "" || s.InputHashSpecification == "" ||
		s.ConfigHash == "" || len(s.VersionSet) == 0 || s.RetryPolicyVersion == "" || s.ResultDeliveryPolicy == nil ||
		s.RetryCutoffAt.IsZero() || s.RetryAvailable == nil {
		return false
	}

	switch s.Status {
	case track.Pending, track.Running, track.Cancelled:
		return true
	case track.Completed:
		return s.TerminalPayloadID != "" && len(s.TerminalPayloadID) <= maxPayloadIDBytes &&
			!strings.ContainsRune(s.TerminalPayloadID, 0) && domain.IsSHA256(s.ResultHash)
	case track.Failed:
		return s.Failure != nil && s.Failure.Code != "" && s.Failure.Retryable != nil
	default:
		return false
	}
}
