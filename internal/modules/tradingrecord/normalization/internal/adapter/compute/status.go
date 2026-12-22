package compute

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/normalization/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

var _ port.NormalizationPoller = (*Client)(nil)

// maxStatusBytes covers the version set, whose instrument terms map grows with the traded instruments.
const maxStatusBytes = 256 * 1024

const jobPath = "/trading-review/normalization-jobs/"

// Status reads one job. Its result carries no reply content beyond the listed fields.
func (c *Client) Status(ctx context.Context, query port.StatusQuery) port.Job {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.authorized(call, http.MethodGet, jobPath+url.PathEscape(query.JobID), nil)
	if !ok || query.JobID == "" {
		return port.Job{Outcome: port.StatusUnavailable}
	}
	response, err := c.http.Do(request)
	if err != nil {
		return port.Job{Outcome: port.StatusUnavailable}
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return found(response, query)
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
		return refusedStatus("INTERNAL_ERROR")
	}
	return port.Job{Outcome: port.StatusUnavailable}
}

func found(response *http.Response, query port.StatusQuery) port.Job {
	var reply struct {
		JobID              string          `json:"jobId"`
		LogicalJobID       string          `json:"coreLogicalJobId"`
		RunID              string          `json:"coreNormalizationRunId"`
		Status             string          `json:"status"`
		AttemptToken       string          `json:"attemptToken"`
		DeletionGeneration int64           `json:"deletionGeneration"`
		GrantRevision      int64           `json:"grantRevision"`
		InputSetHash       string          `json:"expectedInputSetHash"`
		HashSpecification  string          `json:"hashSpecificationVersion"`
		TargetVersionSet   json.RawMessage `json:"targetVersionSet"`
		SchemaVersion      string          `json:"resultSchemaVersion"`
		ResultHash         string          `json:"resultHashSpecificationVersion"`
		GrantAction        string          `json:"grantAction"`
		GrantDeadline      *time.Time      `json:"grantRefreshDeadlineAt"`
		Failure            *struct {
			Code string `json:"code"`
		} `json:"failure"`
	}
	if !decodeLimited(response, maxStatusBytes, &reply) {
		return port.Job{Outcome: port.StatusUnavailable}
	}
	if reply.JobID != query.JobID || reply.LogicalJobID != query.DispatchID || reply.RunID != query.RunID {
		return refusedStatus("INTERNAL_ERROR")
	}
	if reply.SchemaVersion != query.ResultSchemaVersion || reply.ResultHash != query.ResultHashSpecification {
		return refusedStatus("RESULT_VERSION_PIN_MISMATCH")
	}

	job := port.Job{
		Outcome: port.StatusFound, State: port.JobState(reply.Status), AttemptToken: reply.AttemptToken,
		DeletionGeneration: reply.DeletionGeneration, GrantRevision: reply.GrantRevision,
		InputSetHash: reply.InputSetHash, HashSpecification: reply.HashSpecification,
		TargetVersionSet: reply.TargetVersionSet, GrantAction: port.GrantAction(reply.GrantAction),
	}
	// A terminal reply has no grant fields.
	if job.GrantAction == "" {
		job.GrantAction = port.NoGrantAction
	}
	if reply.GrantDeadline != nil {
		job.GrantDeadline = *reply.GrantDeadline
	}
	if reply.Failure != nil {
		job.FailureCode = reply.Failure.Code
	}
	return job
}

type updateBody struct {
	Mode                  port.GrantAction `json:"mode"`
	ExpectedGrantRevision int64            `json:"expectedGrantRevision"`
	ExpectedAttemptToken  string           `json:"expectedAttemptToken"`
	NextAttemptToken      string           `json:"nextAttemptToken"`
	ExpectedInputSetHash  string           `json:"expectedInputSetHash"`
	VersionSetHash        string           `json:"versionSetHash"`
	DeletionGeneration    int64            `json:"deletionGeneration"`
	ArtifactAccessGrants  []grantBody      `json:"artifactAccessGrants"`
}

// UpdateGrants sends one conditional update. A repeat is a new request with new grants and a new key.
func (c *Client) UpdateGrants(ctx context.Context, update port.GrantUpdate) port.UpdateOutcome {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	body, err := json.Marshal(updateBody{
		Mode: update.Mode, ExpectedGrantRevision: update.ExpectedGrantRevision,
		ExpectedAttemptToken: update.ExpectedAttemptToken, NextAttemptToken: update.NextAttemptToken,
		ExpectedInputSetHash: update.InputFingerprint, VersionSetHash: update.VersionSetHash,
		DeletionGeneration: update.DeletionGeneration, ArtifactAccessGrants: grantBodies(update.Grants),
	})
	if err != nil {
		return port.UpdateUnknown
	}
	request, ok := c.authorized(call, http.MethodPost, jobPath+url.PathEscape(update.JobID)+"/grant-updates", body)
	if !ok {
		return port.UpdateUnknown
	}
	request.Header.Set("Idempotency-Key", update.UpdateKey)
	response, err := c.http.Do(request)
	if err != nil {
		return port.UpdateUnknown
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
		return port.UpdateAccepted
	case http.StatusConflict:
		return port.UpdateConflict
	case http.StatusUnprocessableEntity:
		// Grants Compute saw as expired are issued again on a later poll.
		if unprocessable(response).Outcome == port.SubmitNotStored {
			return port.UpdateUnknown
		}
		return port.UpdateRefused
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return port.UpdateRefused
	}
	return port.UpdateUnknown
}

// authorized builds a request with the internal key. A nil body sends none.
func (c *Client) authorized(ctx context.Context, method, path string, body []byte) (*http.Request, bool) {
	key, ok := c.key(ctx)
	if !ok {
		return nil, false
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.origin+path, reader)
	if err != nil {
		return nil, false
	}
	// The transport would otherwise resend an Idempotency-Key request on a broken reused connection.
	request.GetBody = nil
	request.Header.Set("X-Internal-Api-Key", key)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if tracecontext.Inject(ctx, request.Header) != nil {
		return nil, false
	}
	return request, true
}

func refusedStatus(code string) port.Job {
	return port.Job{Outcome: port.StatusRefused, Code: code}
}
