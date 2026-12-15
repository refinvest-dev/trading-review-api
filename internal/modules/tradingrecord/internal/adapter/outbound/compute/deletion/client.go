// Package deletion calls Compute's Normalization runtime deletion endpoint.
package deletion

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
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

type Client struct {
	origin     string
	credential func(context.Context) (string, error)
	transport  *http.Transport
	http       *http.Client
}

type Options struct {
	Origin     string
	RootCAs    *x509.CertPool
	Credential func(context.Context) (string, error)
	Timeout    time.Duration
}

const maxReplyBytes = 4096

var runID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func New(options Options) (*Client, error) {
	origin, err := url.Parse(options.Origin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Opaque != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" ||
		origin.RawPath != "" || (origin.Path != "" && origin.Path != "/") ||
		options.Credential == nil || options.Timeout <= 0 {
		return nil, bookdelete.ErrNormalizationConfig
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

func (c *Client) Purge(ctx context.Context, command bookdelete.NormalizationDeletion) (bookdelete.NormalizationResult, error) {
	target := command.Target
	return c.purge(ctx, target.RunID, target.SessionID, target.SourceDeletionGeneration, command.RequestID, command.Generation)
}

func (c *Client) purge(ctx context.Context, run string, sessionID, sourceGeneration, requestID, generation int64) (bookdelete.NormalizationResult, error) {
	var empty bookdelete.NormalizationResult
	if !runID.MatchString(run) || run == "00000000-0000-0000-0000-000000000000" ||
		sessionID <= 0 || sourceGeneration < 0 || requestID <= 0 || generation <= 0 {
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
	wire := requestBody{
		SessionID: strconv.FormatInt(sessionID, 10), SourceGeneration: sourceGeneration,
		RequestID: strconv.FormatInt(requestID, 10), Generation: generation,
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return empty, bookdelete.ErrInvalidArgument
	}
	request, err := http.NewRequestWithContext(call, http.MethodPut,
		c.origin+"/trading-review/normalization-runs/"+run+"/deletion", bytes.NewReader(body))
	if err != nil {
		return empty, bookdelete.ErrNormalizationConfig
	}
	request.GetBody = nil
	request.Header.Set("X-Internal-Api-Key", key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if err := tracecontext.Inject(call, request.Header); err != nil {
		return empty, bookdelete.ErrNormalizationUnavailable
	}

	response, err := c.http.Do(request)
	if err != nil {
		return empty, dependencyError(call)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict {
		return empty, bookdelete.ErrNormalizationConflict
	}
	if response.StatusCode != http.StatusOK {
		return empty, bookdelete.ErrNormalizationUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || response.Header.Get("Content-Encoding") != "" {
		return empty, bookdelete.ErrNormalizationReceipt
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))
	if err != nil {
		return empty, dependencyError(call)
	}
	if len(raw) > maxReplyBytes {
		return empty, bookdelete.ErrNormalizationReceipt
	}
	return decode(raw, run, wire)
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
	return bookdelete.ErrNormalizationUnavailable
}
