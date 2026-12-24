// Package compute calls Compute's Analytics job creation.
package compute

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/inputgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/submission/internal/port"
)

var _ port.Compute = (*Client)(nil)

var ErrConfig = errors.New("invalid Analytics Compute settings")

const (
	createPath = "/trading-review/analytics-jobs"

	// A status answer echoes the version set and a failure; no part of it is large.
	maxReplyBytes = 64 << 10
	// maxJobIDBytes is the width of the column that stores the job.
	maxJobIDBytes      = 160
	maxRetryAfter      = 24 * 60 * 60
	maxAttempts        = 3
	codeInternal       = "INTERNAL_ERROR"
	codeCapacity       = "TRADING_REVIEW_CAPACITY_EXCEEDED"
	codeRunDeleted     = "RUN_DELETED"
	codeInputReference = "INPUT_REFERENCE_EXPIRED"
)

// publicRejections are the codes of a 422 that are also public failure codes, so they are reported as they are
// (D9-5). Any other refusal is a defect of this service.
var publicRejections = map[string]bool{
	"INPUT_SCHEMA_UNSUPPORTED":      true,
	"VERSION_INCOMPATIBLE":          true,
	"INPUT_HASH_MISMATCH":           true,
	"ARTIFACT_IDENTITY_CONFLICT":    true,
	"ANALYSIS_CONFIG_HASH_MISMATCH": true,
}

var jobStatuses = map[string]bool{
	"PENDING": true, "RUNNING": true, "COMPLETED": true, "FAILED": true, "CANCELLED": true,
}

type Options struct {
	Origin     string
	RootCAs    *x509.CertPool
	Credential func(context.Context) (string, error)
	Timeout    time.Duration
}

type Client struct {
	origin     string
	credential func(context.Context) (string, error)
	transport  *http.Transport
	http       *http.Client
}

func New(options Options) (*Client, error) {
	origin, err := url.Parse(options.Origin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Opaque != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		origin.RawPath != "" || (origin.Path != "" && origin.Path != "/") ||
		options.Credential == nil || options.Timeout <= 0 {
		return nil, ErrConfig
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if options.RootCAs != nil {
		tlsConfig.RootCAs = options.RootCAs.Clone()
	}
	dialer := &net.Dialer{Timeout: options.Timeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: dialer.DialContext, TLSClientConfig: tlsConfig, TLSHandshakeTimeout: options.Timeout,
		DisableCompression: true, MaxResponseHeaderBytes: 8192, IdleConnTimeout: 30 * time.Second,
	}

	return &Client{
		origin: strings.TrimSuffix(origin.String(), "/"), credential: options.Credential, transport: transport,
		http: &http.Client{Transport: transport, Timeout: options.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (c *Client) Close() { c.transport.CloseIdleConnections() }

type reference struct {
	CoreReferenceID string    `json:"coreReferenceId"`
	MediaType       string    `json:"mediaType"`
	ByteSize        int64     `json:"byteSize"`
	SHA256          string    `json:"sha256"`
	AccessURI       string    `json:"accessUri"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

type delivery struct {
	PolicyVersion   string `json:"policyVersion"`
	TransportMode   string `json:"transportMode"`
	MaxPayloadBytes int64  `json:"maxPayloadBytes"`
}

type createBody struct {
	CoreLogicalJobID        string          `json:"coreLogicalJobId"`
	CoreAnalysisRunID       string          `json:"coreAnalysisRunId"`
	LedgerRevisionID        string          `json:"ledgerRevisionId"`
	LedgerRevisionContent   reference       `json:"ledgerRevisionContent"`
	ReconciliationManifest  reference       `json:"reconciliationManifest"`
	InputIdentity           json.RawMessage `json:"inputIdentity"`
	TargetVersionSet        json.RawMessage `json:"targetVersionSet"`
	AnalysisConfig          json.RawMessage `json:"analysisConfig"`
	AnalysisConfigHash      string          `json:"analysisConfigHash"`
	CapabilitySnapshot      []string        `json:"capabilitySnapshot"`
	ExpectedInputHash       string          `json:"expectedInputHash"`
	InputHashSpecification  string          `json:"inputHashSpecificationVersion"`
	ResultSchemaVersion     string          `json:"resultSchemaVersion"`
	ResultHashSpecification string          `json:"resultHashSpecificationVersion"`
	RetryPolicyVersion      string          `json:"retryPolicyVersion"`
	ResultDeliveryPolicy    delivery        `json:"resultDeliveryPolicy"`
	DeletionGeneration      int64           `json:"deletionGeneration"`
	AttemptToken            string          `json:"attemptToken"`
}

// Create sends the create once.
func (c *Client) Create(ctx context.Context, create port.Create) port.Reply {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.request(call, create)
	if !ok {
		return port.Reply{Outcome: port.NotSent}
	}
	response, err := c.http.Do(request)
	if err != nil {
		// Compute may have accepted this create before the answer was lost.
		return port.Reply{Outcome: port.Unknown}
	}
	defer response.Body.Close()

	return classify(response, create)
}

func (c *Client) request(ctx context.Context, create port.Create) (*http.Request, bool) {
	runID := strconv.FormatInt(create.RunID, 10)
	body, err := json.Marshal(createBody{
		CoreLogicalJobID:        runID,
		CoreAnalysisRunID:       runID,
		LedgerRevisionID:        create.LedgerRevisionID,
		LedgerRevisionContent:   file(create.Grants.LedgerRevisionContent, create.Grants.ExpiresAt),
		ReconciliationManifest:  file(create.Grants.ReconciliationManifest, create.Grants.ExpiresAt),
		InputIdentity:           create.Binding.InputIdentityJSON,
		TargetVersionSet:        create.VersionSet,
		AnalysisConfig:          create.Config,
		AnalysisConfigHash:      create.ConfigHash,
		CapabilitySnapshot:      append([]string{}, create.Binding.CapabilitySnapshot...),
		ExpectedInputHash:       create.Binding.AnalysisInputHash,
		InputHashSpecification:  domain.InputHashSpecification,
		ResultSchemaVersion:     create.ResultSchemaVersion,
		ResultHashSpecification: create.ResultHashSpecification,
		RetryPolicyVersion:      create.RetryPolicyVersion,
		ResultDeliveryPolicy: delivery{
			PolicyVersion: domain.ResultDeliveryPolicy, TransportMode: domain.ResultTransportMode,
			MaxPayloadBytes: create.MaxPayloadBytes,
		},
		DeletionGeneration: create.DeletionGeneration,
		AttemptToken:       create.AttemptToken,
	})
	if err != nil || ctx.Err() != nil {
		return nil, false
	}

	key, err := c.credential(ctx)
	if err != nil || key == "" || len(key) > 512 || strings.ContainsAny(key, "\r\n") {
		return nil, false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+createPath, bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	// A transport retry would resend without the caller knowing; the Dispatch owns every resend.
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Internal-Api-Key", key)
	request.Header.Set("Idempotency-Key", create.ComputeKey)

	return request, true
}

func file(grant inputgrant.Grant, expires time.Time) reference {
	return reference{
		CoreReferenceID: grant.CoreReferenceID, MediaType: grant.MediaType, ByteSize: grant.ByteSize,
		SHA256: grant.SHA256, AccessURI: grant.AccessURI, ExpiresAt: expires.UTC(),
	}
}

// classify follows the response table of D9-3. An answer that proves nothing is Unknown.
func classify(response *http.Response, create port.Create) port.Reply {
	switch status := response.StatusCode; status {
	case http.StatusAccepted, http.StatusOK:
		return confirmed(response, create, status == http.StatusAccepted)
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed:
		return port.Reply{Outcome: port.Refused}
	case http.StatusServiceUnavailable:
		return unavailable(response)
	case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
		return refusal(response)
	default:
		return port.Reply{Outcome: port.Unknown}
	}
}

// unavailable proves that nothing was stored only for the exact capacity answer.
func unavailable(response *http.Response) port.Reply {
	seconds, err := strconv.Atoi(response.Header.Get("Retry-After"))
	code, ok := errorCode(response)
	if err != nil || seconds <= 0 || !ok || code != codeCapacity {
		return port.Reply{Outcome: port.Unknown}
	}

	return port.Reply{Outcome: port.Capacity, RetryAfter: time.Duration(min(seconds, maxRetryAfter)) * time.Second}
}

// refusal reads a 400, 409 or 422. Compute decides all of them before it stores a job.
func refusal(response *http.Response) port.Reply {
	code, ok := errorCode(response)
	if !ok {
		return port.Reply{Outcome: port.Unknown}
	}
	if response.StatusCode == http.StatusConflict {
		switch code {
		case codeRunDeleted:
			return port.Reply{Outcome: port.Deleted}
		case codeInputReference:
			return port.Reply{Outcome: port.Expired}
		}
	}
	if response.StatusCode == http.StatusUnprocessableEntity && publicRejections[code] {
		return port.Reply{Outcome: port.Rejected, Code: code}
	}

	return port.Reply{Outcome: port.Rejected, Code: codeInternal}
}

type accepted struct {
	JobID              string    `json:"jobId"`
	LogicalJobID       string    `json:"coreLogicalJobId"`
	RunID              string    `json:"coreAnalysisRunId"`
	Kind               string    `json:"kind"`
	Status             string    `json:"status"`
	CreatedAt          time.Time `json:"createdAt"`
	Attempt            int       `json:"attempt"`
	AttemptToken       string    `json:"attemptToken"`
	DeletionGeneration *int64    `json:"deletionGeneration"`
	GrantRevision      *int64    `json:"grantRevision"`
	ExpectedInputHash  string    `json:"expectedInputHash"`

	// Only a status answer of an existing job has the following.
	InputHashSpecification string `json:"inputHashSpecificationVersion"`
	AnalysisConfigHash     string `json:"analysisConfigHash"`
	TargetVersionSet       struct {
		VersionSetHash string `json:"versionSetHash"`
	} `json:"targetVersionSet"`
	RetryPolicyVersion   string    `json:"retryPolicyVersion"`
	ResultDeliveryPolicy delivery  `json:"resultDeliveryPolicy"`
	RetryCutoffAt        time.Time `json:"retryCutoffAt"`
}

// confirmed takes a 202 or the 200 of a replay only when it describes the job of exactly this create. An
// answer that does not may still mean a job exists.
func confirmed(response *http.Response, create port.Create, fresh bool) port.Reply {
	var reply accepted
	if !decode(response, &reply) || !reply.matches(create, fresh) {
		return port.Reply{Outcome: port.Unknown}
	}

	job := port.Job{
		ID: reply.JobID, Attempt: reply.Attempt, GrantRevision: *reply.GrantRevision,
		CreatedAt: reply.CreatedAt.UTC(),
	}
	if !fresh {
		job.RetryCutoffAt = reply.RetryCutoffAt.UTC()
	}

	return port.Reply{Outcome: port.Confirmed, Job: job}
}

func (r accepted) matches(create port.Create, fresh bool) bool {
	runID := strconv.FormatInt(create.RunID, 10)
	if r.JobID == "" || len(r.JobID) > maxJobIDBytes || strings.ContainsRune(r.JobID, 0) ||
		r.LogicalJobID != runID || r.RunID != runID || r.Kind != "ANALYTICS" || r.CreatedAt.IsZero() ||
		r.DeletionGeneration == nil || *r.DeletionGeneration != create.DeletionGeneration ||
		r.GrantRevision == nil || r.ExpectedInputHash != create.Binding.AnalysisInputHash {
		return false
	}
	if fresh {
		return r.Status == "PENDING" && r.Attempt == 1 && *r.GrantRevision == 0 && r.AttemptToken == create.AttemptToken
	}

	return jobStatuses[r.Status] && r.Attempt >= 1 && r.Attempt <= maxAttempts && *r.GrantRevision >= 0 &&
		(r.Attempt > 1 && r.AttemptToken != "" || r.AttemptToken == create.AttemptToken) &&
		r.InputHashSpecification == domain.InputHashSpecification && r.AnalysisConfigHash == create.ConfigHash &&
		r.TargetVersionSet.VersionSetHash == create.VersionSetHash &&
		r.RetryPolicyVersion == create.RetryPolicyVersion &&
		r.ResultDeliveryPolicy == delivery{
			PolicyVersion: domain.ResultDeliveryPolicy, TransportMode: domain.ResultTransportMode,
			MaxPayloadBytes: create.MaxPayloadBytes,
		} && !r.RetryCutoffAt.IsZero()
}

func errorCode(response *http.Response) (string, bool) {
	var reply struct {
		Code string `json:"code"`
	}

	return reply.Code, decode(response, &reply) && reply.Code != ""
}

func decode(response *http.Response, into any) bool {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || response.Header.Get("Content-Encoding") != "" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))

	return err == nil && len(raw) <= maxReplyBytes && json.Unmarshal(raw, into) == nil
}
