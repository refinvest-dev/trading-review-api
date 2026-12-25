// Package compute fetches the terminal result of an Analytics job from Compute and acknowledges it.
package compute

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/publication/internal/port"
)

var _ port.Compute = (*Client)(nil)

var ErrConfig = errors.New("invalid Analytics result settings")

type Options struct {
	Origin     string
	RootCAs    *x509.CertPool
	Credential func(context.Context) (string, error)
	// Timeout is of one descriptor call, and of a download until its headers arrive.
	Timeout time.Duration
	// TransferTimeout is of one whole download.
	TransferTimeout time.Duration
}

type Client struct {
	origin          string
	credential      func(context.Context) (string, error)
	timeout         time.Duration
	transferTimeout time.Duration
	transport       *http.Transport
	http            *http.Client
}

func New(options Options) (*Client, error) {
	origin, err := url.Parse(options.Origin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Opaque != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		origin.RawPath != "" || (origin.Path != "" && origin.Path != "/") ||
		options.Credential == nil || options.Timeout <= 0 || options.TransferTimeout < options.Timeout {
		return nil, ErrConfig
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if options.RootCAs != nil {
		tlsConfig.RootCAs = options.RootCAs.Clone()
	}
	dialer := &net.Dialer{Timeout: options.Timeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: dialer.DialContext, TLSClientConfig: tlsConfig, TLSHandshakeTimeout: options.Timeout,
		ResponseHeaderTimeout: options.Timeout, DisableCompression: true, MaxResponseHeaderBytes: 8192,
		IdleConnTimeout: 30 * time.Second,
	}

	return &Client{
		origin: strings.TrimSuffix(origin.String(), "/"), credential: options.Credential,
		timeout: options.Timeout, transferTimeout: options.TransferTimeout, transport: transport,
		http: &http.Client{Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (c *Client) Close() { c.transport.CloseIdleConnections() }

// get asks for one resource by its ID.
func (c *Client) get(ctx context.Context, before, id, after, accept string) (*http.Response, bool) {
	return c.send(ctx, http.MethodGet, before, id, after, nil, map[string]string{"Accept": accept})
}

// send makes one request about the resource with the ID. No address from an answer is ever followed.
func (c *Client) send(ctx context.Context, method, before, id, after string, body io.Reader,
	headers map[string]string,
) (*http.Response, bool) {
	// The ID is one path segment. Escaping does not protect the two that name another path.
	if id == "" || id == "." || id == ".." {
		return nil, false
	}
	key, err := c.credential(ctx)
	if err != nil || key == "" || len(key) > 512 || strings.ContainsAny(key, "\r\n") {
		return nil, false
	}
	request, err := http.NewRequestWithContext(ctx, method, c.origin+before+url.PathEscape(id)+after, body)
	if err != nil {
		return nil, false
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("X-Internal-Api-Key", key)

	response, err := c.http.Do(request)

	return response, err == nil
}

// serves reports whether Compute has the route that takes a POST at a path. Compute gives JOB_NOT_FOUND for every path
// under /trading-review/ that it does not have as well as for a missing job. It refuses the method of a GET where only
// a POST is served, so such a GET shows the route and changes nothing. known is false when the answer says neither.
func (c *Client) serves(ctx context.Context, before, id, after string) (served, known bool) {
	response, ok := c.get(ctx, before, id, after, "application/json")
	if !ok {
		return false, false
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusMethodNotAllowed:
		return true, true
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		return false, true
	default:
		return false, false
	}
}

// Codes of Compute's own answers. A 404 without one of them is a route that is not there.
const (
	codeJobNotFound     = "JOB_NOT_FOUND"
	codeNotAvailable    = "RESULT_NOT_AVAILABLE"
	codePayloadNotFound = "PAYLOAD_NOT_FOUND"
	codePayloadExpired  = "RESULT_PAYLOAD_EXPIRED"
)

// refusal classifies an answer that is not a 200. code is the one Compute gave, if it gave one.
func refusal(response *http.Response) (outcome port.Outcome, code string) {
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusMethodNotAllowed:
		return port.Refused, ""
	case http.StatusNotFound, http.StatusGone, http.StatusConflict:
	default:
		return port.Unavailable, ""
	}

	code = errorCode(response)
	switch {
	case code == codePayloadExpired && response.StatusCode != http.StatusConflict:
		return port.Expired, code
	case code == codeJobNotFound, code == codeNotAvailable, code == codePayloadNotFound:
		return port.Unknown, code
	case response.StatusCode == http.StatusNotFound:
		return port.Refused, code
	default:
		return port.Unavailable, code
	}
}

// errorCode is the code of an error answer, or empty when the answer is not one of Compute's.
func errorCode(response *http.Response) string {
	var reply struct {
		Code string `json:"code"`
	}
	raw, ok := document(response)
	if !ok || json.Unmarshal(raw, &reply) != nil {
		return ""
	}

	return reply.Code
}
