package compute

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	result "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

const (
	jobsPath = "/trading-review/analytics-jobs/"

	// A descriptor has a version set, six counts and six digests; no part of it is large.
	maxReplyBytes = 64 << 10
	// maxPayloadIDBytes is the width of the column that stores the payload.
	maxPayloadIDBytes = 160
)

// descriptor is AnalyticsTerminalResultDescriptor. The schema allows no other property.
type descriptor struct {
	JobID                   string          `json:"jobId"`
	LogicalJobID            string          `json:"coreLogicalJobId"`
	RunID                   string          `json:"coreAnalysisRunId"`
	PayloadID               string          `json:"payloadId"`
	TransportMode           string          `json:"transportMode"`
	DeliveryPolicyVersion   string          `json:"resultDeliveryPolicyVersion"`
	MediaType               string          `json:"mediaType"`
	ContentEncoding         string          `json:"contentEncoding"`
	ByteSize                int64           `json:"byteSize"`
	PayloadSHA256           string          `json:"payloadSha256"`
	AttemptToken            string          `json:"attemptToken"`
	DeletionGeneration      *int64          `json:"deletionGeneration"`
	InputHash               string          `json:"inputHash"`
	InputHashSpecification  string          `json:"inputHashSpecificationVersion"`
	ConfigHash              string          `json:"analysisConfigHash"`
	VersionSet              json.RawMessage `json:"targetVersionSet"`
	ResultSchemaVersion     string          `json:"resultSchemaVersion"`
	ResultHashSpecification string          `json:"resultHashSpecificationVersion"`
	Counts                  json.RawMessage `json:"counts"`
	SectionDigests          json.RawMessage `json:"sectionDigests"`
	EvidenceHash            string          `json:"evidenceHash"`
	ResultHash              string          `json:"resultHash"`
	CreatedAt               time.Time       `json:"createdAt"`
	ExpiresAt               time.Time       `json:"expiresAt"`
}

// Descriptor asks once for the terminal result of a job.
func (c *Client) Descriptor(ctx context.Context, jobID string) port.Lookup {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	response, ok := c.get(ctx, jobsPath, jobID, "/result", "application/json")
	if !ok {
		return port.Lookup{Outcome: port.Unavailable}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		outcome, code := refusal(response)
		if code == codeJobNotFound {
			outcome = c.missing(ctx, jobID)
		}
		return port.Lookup{Outcome: outcome}
	}

	// What is not JSON came from something in between, not from Compute.
	raw, ok := document(response)
	if !ok || !json.Valid(raw) {
		return port.Lookup{Outcome: port.Unavailable}
	}
	found, ok := described(raw)
	if !ok {
		return port.Lookup{Outcome: port.Malformed}
	}

	return port.Lookup{Outcome: port.Received, Descriptor: found}
}

// missing judges a JOB_NOT_FOUND about a completed job.
func (c *Client) missing(ctx context.Context, jobID string) port.Outcome {
	served, known := c.serves(ctx, jobsPath, jobID, "/cancellation")
	switch {
	case !known:
		return port.Unavailable
	case !served:
		return port.Refused
	default:
		return port.Unknown
	}
}

// described reads the document by its schema. Whether the values are the ones of the Run is judged later.
func described(raw []byte) (result.Descriptor, bool) {
	var d descriptor
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil {
		return result.Descriptor{}, false
	}
	for _, required := range []string{d.JobID, d.LogicalJobID, d.RunID, d.PayloadID, d.TransportMode,
		d.DeliveryPolicyVersion, d.MediaType, d.ContentEncoding, d.PayloadSHA256, d.AttemptToken, d.InputHash,
		d.InputHashSpecification, d.ConfigHash, d.ResultSchemaVersion, d.ResultHashSpecification, d.EvidenceHash,
		d.ResultHash} {
		if required == "" || strings.ContainsRune(required, 0) {
			return result.Descriptor{}, false
		}
	}
	counts, countsErr := canonicaljson.Decode(string(d.Counts))
	digests, digestsErr := canonicaljson.Decode(string(d.SectionDigests))
	_, isObject := counts.(map[string]any)
	_, isArray := digests.([]any)
	if countsErr != nil || digestsErr != nil || !isObject || !isArray || len(d.VersionSet) == 0 || d.DeletionGeneration == nil ||
		len(d.PayloadID) > maxPayloadIDBytes || d.CreatedAt.IsZero() || d.ExpiresAt.IsZero() {
		return result.Descriptor{}, false
	}

	return result.Descriptor{
		JobID: d.JobID, LogicalJobID: d.LogicalJobID, RunID: d.RunID, PayloadID: d.PayloadID,
		TransportMode: d.TransportMode, DeliveryPolicyVersion: d.DeliveryPolicyVersion, MediaType: d.MediaType,
		ContentEncoding: d.ContentEncoding, ByteSize: d.ByteSize, PayloadSHA256: d.PayloadSHA256,
		AttemptToken: d.AttemptToken, DeletionGeneration: *d.DeletionGeneration, InputHash: d.InputHash,
		InputHashSpecification: d.InputHashSpecification, ConfigHash: d.ConfigHash, VersionSet: d.VersionSet,
		ResultSchemaVersion: d.ResultSchemaVersion, ResultHashSpecification: d.ResultHashSpecification,
		Counts: counts, SectionDigests: digests, EvidenceHash: d.EvidenceHash, ResultHash: d.ResultHash,
		ExpiresAt: d.ExpiresAt,
	}, true
}

// document reads a small JSON answer.
func document(response *http.Response) ([]byte, bool) {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || !identity(response) {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))

	return raw, err == nil && len(raw) <= maxReplyBytes
}

func identity(response *http.Response) bool {
	encoding := response.Header.Get("Content-Encoding")

	return encoding == "" || strings.EqualFold(encoding, "identity")
}
