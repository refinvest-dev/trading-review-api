// Package compute calls what Compute offers on a confirmed Analytics job: its status, new input grants and
// cancellation.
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
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/tracking/internal/port"
)

var _ port.Compute = (*Client)(nil)

var ErrConfig = errors.New("invalid Analytics Compute settings")

const (
	jobsPath = "/trading-review/analytics-jobs/"

	// A status answer echoes the version set and a failure; no part of it is large.
	maxReplyBytes = 64 << 10
	maxAttempts   = 3

	codeJobNotFound = "JOB_NOT_FOUND"

	cancellation = "/cancellation"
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

// call sends one request and hands its answer, if one comes, to classify. It reports whether the request could be
// made: one that was made may have reached Compute even without an answer.
func (c *Client) call(ctx context.Context, method, jobID, operation, key string, body []byte,
	classify func(*http.Response),
) bool {
	call, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	request, ok := c.request(call, method, jobID, operation, body)
	if !ok || call.Err() != nil {
		return false
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return true
	}
	defer response.Body.Close()
	classify(response)

	return true
}

func (c *Client) request(ctx context.Context, method, jobID, operation string, body []byte) (*http.Request, bool) {
	// The ID is one path segment. Escaping does not protect the two that name another path.
	if jobID == "" || jobID == "." || jobID == ".." {
		return nil, false
	}
	credential, err := c.credential(ctx)
	if err != nil || credential == "" || len(credential) > 512 || strings.ContainsAny(credential, "\r\n") {
		return nil, false
	}
	var content io.Reader
	if body != nil {
		content = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method,
		c.origin+jobsPath+url.PathEscape(jobID)+operation, content)
	if err != nil {
		return nil, false
	}
	// Without GetBody net/http does not resend a body on its own: the Dispatch owns every resend of new grants. A
	// cancellation has no body and may be resent under its one key.
	request.GetBody = nil
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Internal-Api-Key", credential)

	return request, true
}

// notFound reads a 404. Only Compute's own code can say that the job is gone, and missing has to confirm it; any
// other is a route that is not there.
func notFound(response *http.Response) port.Outcome {
	if code, ok := errorCode(response); ok && code == codeJobNotFound {
		return port.NotFound
	}

	return port.Refused
}

// missing confirms that a job Compute gave JOB_NOT_FOUND for is missing. Compute gives the code for every path under
// /trading-review/ that it does not have as well, which is a wrong address or release and no fact about the job. It
// refuses the method of a GET where only a POST is served, so such a GET shows the route and changes nothing.
func (c *Client) missing(ctx context.Context, jobID string) port.Outcome {
	outcome := port.Unavailable
	c.call(ctx, http.MethodGet, jobID, cancellation, "", nil, func(response *http.Response) {
		switch response.StatusCode {
		case http.StatusMethodNotAllowed:
			outcome = port.NotFound
		case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
			outcome = port.Refused
		}
	})

	return outcome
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
