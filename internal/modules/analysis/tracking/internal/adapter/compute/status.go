// Package compute asks Compute for the status of an Analytics job.
package compute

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
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	track "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/domain"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

var _ port.Compute = (*Client)(nil)

var ErrConfig = errors.New("invalid Analytics Compute settings")

const (
	jobsPath = "/trading-review/analytics-jobs/"

	// A status answer echoes the version set and a failure; no part of it is large.
	maxReplyBytes = 64 << 10
	// maxPayloadIDBytes is the width of the column that stores the payload.
	maxPayloadIDBytes = 160
	maxAttempts       = 3
	codeJobNotFound   = "JOB_NOT_FOUND"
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

// Status asks once. An answer that proves nothing is Unavailable.
func (c *Client) Status(ctx context.Context, jobID string) port.Reply {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.request(call, jobID)
	if !ok {
		return port.Reply{Outcome: port.Unavailable}
	}
	response, err := c.http.Do(request)
	if err != nil {
		return port.Reply{Outcome: port.Unavailable}
	}
	defer response.Body.Close()

	return classify(response)
}

func (c *Client) request(ctx context.Context, jobID string) (*http.Request, bool) {
	// The ID is one path segment. Escaping does not protect the two that name another path.
	if jobID == "" || jobID == "." || jobID == ".." {
		return nil, false
	}
	key, err := c.credential(ctx)
	if err != nil || key == "" || len(key) > 512 || strings.ContainsAny(key, "\r\n") {
		return nil, false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+jobsPath+url.PathEscape(jobID), nil)
	if err != nil {
		return nil, false
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Internal-Api-Key", key)

	return request, true
}

// classify follows D13-6.
func classify(response *http.Response) port.Reply {
	switch response.StatusCode {
	case http.StatusOK:
		return answered(response)
	case http.StatusNotFound:
		// Only Compute's own answer says the job is gone. Any other 404 is a route that is not there.
		var reply struct {
			Code string `json:"code"`
		}
		if decode(response, &reply) && reply.Code == codeJobNotFound {
			return port.Reply{Outcome: port.NotFound}
		}

		return port.Reply{Outcome: port.Refused}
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
		RetryCutoffAt: reply.RetryCutoffAt.UTC(),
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
		s.RetryCutoffAt.IsZero() {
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

func decode(response *http.Response, into any) bool {
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || response.Header.Get("Content-Encoding") != "" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))

	return err == nil && len(raw) <= maxReplyBytes && json.Unmarshal(raw, into) == nil
}
