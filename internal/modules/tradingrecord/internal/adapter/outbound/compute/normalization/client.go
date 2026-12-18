// Package normalization calls Compute's Normalization job endpoints.
package normalization

import (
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

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
)

var _ compute.NormalizationSubmitter = (*Client)(nil)

var ErrConfig = errors.New("invalid Normalization Compute settings")

const (
	maxReplyBytes = 16 * 1024
	// maxJobIDLength is the width of the column that stores the accepted job.
	maxJobIDLength   = 160
	maxRetryAfter    = 24 * 60 * 60
	capacityExceeded = "TRADING_REVIEW_CAPACITY_EXCEEDED"
	staleGrant       = "ARTIFACT_REFERENCE_EXPIRED"
)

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

type grantBody struct {
	CoreArtifactID string    `json:"coreArtifactId"`
	Role           string    `json:"role"`
	RawSHA256      string    `json:"rawSha256"`
	ByteSize       int64     `json:"byteSize"`
	ContentType    string    `json:"contentType"`
	AccessURI      string    `json:"accessUri"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

type createBody struct {
	CoreLogicalJobID       string          `json:"coreLogicalJobId"`
	CoreNormalizationRunID string          `json:"coreNormalizationRunId"`
	CoreImportSessionID    string          `json:"coreImportSessionId"`
	InputIdentity          json.RawMessage `json:"inputIdentity"`
	ArtifactAccessGrants   []grantBody     `json:"artifactAccessGrants"`
	PinnedInstrumentTerms  json.RawMessage `json:"pinnedInstrumentTerms"`
	ExpectedInputSetHash   string          `json:"expectedInputSetHash"`
	ResultDeliveryPolicy   json.RawMessage `json:"resultDeliveryPolicy"`
	ResultSchemaVersion    string          `json:"resultSchemaVersion"`
	ResultHashVersion      string          `json:"resultHashSpecificationVersion"`
	RetryPolicyVersion     string          `json:"retryPolicyVersion"`
	DeletionGeneration     int64           `json:"deletionGeneration"`
	AttemptToken           string          `json:"attemptToken"`
}

// Submit sends one create. It never retries on its own, and its result carries no request or reply content.
func (c *Client) Submit(ctx context.Context, create compute.NormalizationCreate) compute.Submission {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.request(call, create)
	if !ok {
		return compute.Submission{Outcome: compute.SubmitNotSent}
	}
	response, err := c.http.Do(request)
	if err != nil {
		// Compute may have accepted this identity before the reply was lost.
		return compute.Submission{Outcome: compute.SubmitUnknown}
	}
	defer response.Body.Close()
	return classify(response, create)
}

func (c *Client) request(ctx context.Context, create compute.NormalizationCreate) (*http.Request, bool) {
	body, err := json.Marshal(createBody{
		CoreLogicalJobID: create.DispatchID, CoreNormalizationRunID: create.RunID,
		CoreImportSessionID: strconv.FormatInt(create.SessionID, 10), InputIdentity: create.Identity,
		ArtifactAccessGrants: grantBodies(create.Grants), PinnedInstrumentTerms: create.InstrumentTerms,
		ExpectedInputSetHash: create.InputFingerprint, ResultDeliveryPolicy: create.DeliveryPolicy,
		ResultSchemaVersion: create.ResultSchemaVersion, ResultHashVersion: create.ResultHashSpecification,
		RetryPolicyVersion: create.RetryPolicyVersion, DeletionGeneration: create.DeletionGeneration,
		AttemptToken: create.AttemptToken,
	})
	if err != nil {
		return nil, false
	}
	request, ok := c.authorized(ctx, http.MethodPost, "/trading-review/normalization-jobs", body)
	if !ok {
		return nil, false
	}
	request.Header.Set("Idempotency-Key", create.ComputeKey)
	return request, true
}

// key reads the internal credential and refuses values that cannot be a header.
func (c *Client) key(ctx context.Context) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	key, err := c.credential(ctx)
	if err != nil || key == "" || len(key) > 512 || strings.ContainsAny(key, "\r\n") {
		return "", false
	}
	return key, true
}

func grantBodies(grants []artifactgrant.Grant) []grantBody {
	bodies := make([]grantBody, 0, len(grants))
	for _, grant := range grants {
		bodies = append(bodies, grantBody{
			CoreArtifactID: strconv.FormatInt(grant.Artifact.ID, 10), Role: grant.Artifact.Role,
			RawSHA256: grant.Artifact.SHA256, ByteSize: grant.Artifact.ByteSize, ContentType: grant.Artifact.ContentType,
			AccessURI: grant.AccessURI, ExpiresAt: grant.ExpiresAt.UTC(),
		})
	}
	return bodies
}

func classify(response *http.Response, create compute.NormalizationCreate) compute.Submission {
	switch status := response.StatusCode; {
	case status == http.StatusAccepted:
		return accepted(response, create)
	case status == http.StatusServiceUnavailable:
		return unavailable(response)
	case status == http.StatusTooManyRequests || status >= 500:
		return compute.Submission{Outcome: compute.SubmitUnknown}
	case status == http.StatusConflict:
		return rejected(conflictCode(response))
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return rejected("INTERNAL_AUTHENTICATION_FAILED")
	case status == http.StatusUnprocessableEntity:
		return unprocessable(response)
	default:
		return rejected("INTERNAL_REQUEST_CONTRACT_INVALID")
	}
}

func accepted(response *http.Response, create compute.NormalizationCreate) compute.Submission {
	var reply struct {
		JobID             string `json:"jobId"`
		LogicalJobID      string `json:"coreLogicalJobId"`
		RunID             string `json:"coreNormalizationRunId"`
		SchemaVersion     string `json:"resultSchemaVersion"`
		HashSpecification string `json:"resultHashSpecificationVersion"`
	}
	// An unreadable acceptance still means a job may exist.
	if !decodeReply(response, &reply) {
		return compute.Submission{Outcome: compute.SubmitUnknown}
	}
	if reply.JobID == "" || len(reply.JobID) > maxJobIDLength || reply.LogicalJobID != create.DispatchID ||
		reply.RunID != create.RunID {
		return rejected("INTERNAL_REQUEST_CONTRACT_INVALID")
	}
	if reply.SchemaVersion != create.ResultSchemaVersion || reply.HashSpecification != create.ResultHashSpecification {
		return rejected("RESULT_VERSION_PIN_MISMATCH")
	}
	return compute.Submission{Outcome: compute.SubmitAccepted, JobID: reply.JobID}
}

// unavailable proves that nothing was stored only for the exact capacity answer.
func unavailable(response *http.Response) compute.Submission {
	var reply struct {
		Code string `json:"code"`
	}
	seconds, err := strconv.Atoi(response.Header.Get("Retry-After"))
	if err != nil || seconds <= 0 || !decodeReply(response, &reply) || reply.Code != capacityExceeded {
		return compute.Submission{Outcome: compute.SubmitUnknown}
	}
	return compute.Submission{Outcome: compute.SubmitNotStored,
		RetryAfter: time.Duration(min(seconds, maxRetryAfter)) * time.Second}
}

// unprocessable separates grants Compute saw as expired, which it refuses before storing anything, from a
// request that can never be accepted.
func unprocessable(response *http.Response) compute.Submission {
	var reply struct {
		Code string `json:"code"`
	}
	if decodeReply(response, &reply) && reply.Code == staleGrant {
		return compute.Submission{Outcome: compute.SubmitNotStored}
	}
	return rejected("INTERNAL_REQUEST_CONTRACT_INVALID")
}

func conflictCode(response *http.Response) string {
	var reply struct {
		Code string `json:"code"`
	}
	if decodeReply(response, &reply) {
		switch reply.Code {
		case "ARTIFACT_IDENTITY_CONFLICT", "RUN_DELETED":
			return reply.Code
		}
	}
	return "IDEMPOTENCY_PAYLOAD_CONFLICT"
}

func decodeReply(response *http.Response, into any) bool {
	return decodeLimited(response, maxReplyBytes, into)
}

func decodeLimited(response *http.Response, limit int64, into any) bool {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || response.Header.Get("Content-Encoding") != "" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	return err == nil && int64(len(raw)) <= limit && json.Unmarshal(raw, into) == nil
}

func rejected(code string) compute.Submission {
	return compute.Submission{Outcome: compute.SubmitRejected, Code: code}
}
