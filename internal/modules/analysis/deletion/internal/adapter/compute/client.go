// Package compute calls Compute's Analytics runtime deletion operation (deleteTradingAnalyticsRuntime).
package compute

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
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

const maxReplyBytes = 4096

var revisionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func New(options Options) (*Client, error) {
	origin, err := url.Parse(options.Origin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Opaque != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		origin.RawPath != "" || (origin.Path != "" && origin.Path != "/") ||
		options.Credential == nil || options.Timeout <= 0 {
		return nil, bookdelete.ErrAnalysisRuntimeConfig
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

func (c *Client) Close() {
	c.transport.CloseIdleConnections()
}

type requestBody struct {
	RevisionID string `json:"ledgerRevisionId"`
	RequestID  string `json:"deletionRequestId"`
	Generation int64  `json:"deletionGeneration"`
}

// Purge asks Compute to block and remove the Run's runtime. Only a receipt that echoes the request is an answer.
func (c *Client) Purge(
	ctx context.Context, command bookdelete.AnalysisRuntimeDeletion,
) (bookdelete.AnalysisRuntimeResult, error) {
	var empty bookdelete.AnalysisRuntimeResult
	target := command.Target
	if target.RunID <= 0 || !revisionID.MatchString(target.RevisionID) || command.RequestID <= 0 || command.Generation <= 0 {
		return empty, bookdelete.ErrInvalidArgument
	}

	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()
	if err := call.Err(); err != nil {
		return empty, err
	}
	key, err := c.credential(call)
	if err != nil || !validKey(key) {
		return empty, dependencyError(call)
	}
	run := strconv.FormatInt(target.RunID, 10)
	wire := requestBody{
		RevisionID: target.RevisionID, RequestID: strconv.FormatInt(command.RequestID, 10), Generation: command.Generation,
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return empty, bookdelete.ErrInvalidArgument
	}
	request, err := http.NewRequestWithContext(call, http.MethodPut,
		c.origin+"/trading-review/analytics-runs/"+run+"/deletion", bytes.NewReader(body))
	if err != nil {
		return empty, bookdelete.ErrAnalysisRuntimeConfig
	}
	request.GetBody = nil
	request.Header.Set("X-Internal-Api-Key", key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if err := tracecontext.Inject(call, request.Header); err != nil {
		return empty, bookdelete.ErrAnalysisRuntimeUnavailable
	}

	response, err := c.http.Do(request)
	if err != nil {
		return empty, dependencyError(call)
	}
	defer response.Body.Close()
	// The only conflict of this operation is DELETION_IDENTITY_CONFLICT.
	if response.StatusCode == http.StatusConflict {
		return empty, bookdelete.ErrAnalysisRuntimeConflict
	}
	if response.StatusCode != http.StatusOK {
		return empty, bookdelete.ErrAnalysisRuntimeUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || response.Header.Get("Content-Encoding") != "" {
		return empty, bookdelete.ErrAnalysisRuntimeReceipt
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))
	if err != nil {
		return empty, dependencyError(call)
	}
	if len(raw) > maxReplyBytes {
		return empty, bookdelete.ErrAnalysisRuntimeReceipt
	}

	return decode(raw, run, wire)
}

func decode(raw []byte, run string, request requestBody) (bookdelete.AnalysisRuntimeResult, error) {
	var result bookdelete.AnalysisRuntimeResult
	fields, err := strictjson.Object(raw, "coreAnalysisRunId", "ledgerRevisionId", "deletionRequestId",
		"deletionGeneration", "state", "verifiedAbsentAt", "retryAfterSeconds")
	if err != nil || len(fields) != 7 {
		return result, bookdelete.ErrAnalysisRuntimeReceipt
	}
	if text(fields["coreAnalysisRunId"]) != run || text(fields["ledgerRevisionId"]) != request.RevisionID ||
		text(fields["deletionRequestId"]) != request.RequestID ||
		string(fields["deletionGeneration"]) != strconv.FormatInt(request.Generation, 10) {
		return result, bookdelete.ErrAnalysisRuntimeReceipt
	}

	switch text(fields["state"]) {
	case "ABSENT":
		verified, err := time.Parse(time.RFC3339Nano, text(fields["verifiedAbsentAt"]))
		if err != nil || verified.IsZero() || string(fields["retryAfterSeconds"]) != "null" {
			return result, bookdelete.ErrAnalysisRuntimeReceipt
		}
		result.VerifiedAbsentAt = verified
	case "PENDING":
		delay, err := strconv.ParseInt(string(fields["retryAfterSeconds"]), 10, 32)
		if err != nil || delay < 1 || delay > 60 || string(fields["verifiedAbsentAt"]) != "null" {
			return result, bookdelete.ErrAnalysisRuntimeReceipt
		}
		result.RetryAfter = time.Duration(delay) * time.Second
	default:
		return result, bookdelete.ErrAnalysisRuntimeReceipt
	}

	return result, nil
}

func text(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}

	return value
}

func validKey(key string) bool {
	if len(key) == 0 || len(key) > 512 {
		return false
	}
	for i := range len(key) {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}

	return true
}

func dependencyError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	return bookdelete.ErrAnalysisRuntimeUnavailable
}
