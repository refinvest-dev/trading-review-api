// Package coreauthority implements the current Core authority protocol over pinned HTTPS.
package coreauthority

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
	"github.com/refinvest-dev/trading-review-api/internal/platform/tracecontext"
)

const Path = "/internal/trading-review/v1/delegations/check"

type Client struct {
	endpoint   string
	http       *http.Client
	transport  *http.Transport
	credential func(context.Context) (string, error)
	forbidden  [][32]byte
	observe    func(owneradmission.AuthorityFailure)
	closed     atomic.Bool
}

type Options struct {
	Endpoint             string
	RootCAs              *x509.CertPool
	Credential           func(context.Context) (string, error)
	ForbiddenCredentials []string
	Timeout              time.Duration
	MaxConnections       int
	// ObserveFailure is told about each check that ends without a decision, before Check returns.
	// It is not told about a denied Member or a canceled caller. Nil observes nothing.
	ObserveFailure func(owneradmission.AuthorityFailure)
}

var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
var actorPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func New(o Options) (*Client, error) {
	u, err := url.Parse(o.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.EscapedPath() != Path || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		o.Credential == nil || o.Timeout <= 0 || o.MaxConnections < 1 || o.MaxConnections > 1024 || len(o.ForbiddenCredentials) > 128 {
		return nil, owneradmission.ErrConfig
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if o.RootCAs != nil {
		config.RootCAs = o.RootCAs.Clone()
	}
	dialer := &net.Dialer{Timeout: o.Timeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil, DialContext: dialer.DialContext, TLSClientConfig: config,
		DisableCompression: true, ForceAttemptHTTP2: true,
		MaxConnsPerHost: o.MaxConnections, MaxIdleConns: o.MaxConnections, MaxIdleConnsPerHost: o.MaxConnections,
		MaxResponseHeaderBytes: 8192, ResponseHeaderTimeout: o.Timeout, TLSHandshakeTimeout: o.Timeout,
		IdleConnTimeout: 30 * time.Second,
	}
	c := &Client{
		endpoint: u.String(), credential: o.Credential, transport: transport, observe: o.ObserveFailure,
		http: &http.Client{Transport: transport, Timeout: o.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	for _, raw := range o.ForbiddenCredentials {
		if !credentialPattern.MatchString(raw) {
			c.Close()
			return nil, owneradmission.ErrConfig
		}
		c.forbidden = append(c.forbidden, sha256.Sum256([]byte(raw)))
	}
	return c, nil
}

// Close is owned by composition after request drain/join; no caller transport is mutated or closed.
func (c *Client) Close() {
	if c != nil && c.transport != nil {
		c.closed.Store(true)
		c.transport.CloseIdleConnections()
	}
}

func (c *Client) Check(ctx context.Context, expected authority.Expected) (result authority.Decision, err error) {
	if ctx == nil {
		return result, owneradmission.ErrAuthorityUnavailable
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	check := newAttempt()
	defer func() {
		if ctx.Err() != nil {
			result, err = authority.Decision{}, ctx.Err()
		}
		if c != nil && c.observe != nil && isFailure(err) {
			c.observe(check.failure())
		}
	}()
	if c == nil || c.http == nil || c.closed.Load() || !validExpected(expected) {
		return result, owneradmission.ErrAuthorityUnavailable
	}
	probe, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()
	if probe.Err() != nil {
		return result, classify(ctx)
	}
	credential, err := c.credential(probe)
	if err != nil || !credentialPattern.MatchString(credential) {
		return result, classify(ctx)
	}
	hash := sha256.Sum256([]byte(credential))
	for _, forbidden := range c.forbidden {
		if subtle.ConstantTimeCompare(hash[:], forbidden[:]) == 1 {
			return result, owneradmission.ErrAuthorityUnavailable
		}
	}
	if probe.Err() != nil {
		return result, classify(ctx)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return result, owneradmission.ErrAuthorityUnavailable
	}
	checkID := hex.EncodeToString(nonce[:])
	body, err := json.Marshal(struct {
		Delegation    string `json:"delegation"`
		ExpectedActor string `json:"expectedActor"`
		CheckID       string `json:"checkId"`
	}{expected.Token, expected.Actor, checkID})
	if err != nil || len(body) > 8192 {
		return result, owneradmission.ErrAuthorityUnavailable
	}
	request, err := http.NewRequestWithContext(check.trace(probe), http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return result, owneradmission.ErrAuthorityUnavailable
	}
	request.Header.Set("Authorization", "Bearer "+credential)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Cache-Control", "no-store")
	if err := tracecontext.Inject(probe, request.Header); err != nil {
		return result, classify(ctx)
	}
	response, err := c.http.Do(request)
	if err != nil {
		check.fail(err)
		return result, classify(ctx)
	}
	defer response.Body.Close()
	check.status = response.StatusCode
	if response.StatusCode != http.StatusOK {
		check.reach(owneradmission.AuthorityStatus)
		return result, owneradmission.ErrAuthorityUnavailable
	}
	media, parameters, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || media != "application/json" ||
		(parameters["charset"] != "" && !strings.EqualFold(parameters["charset"], "utf-8")) ||
		len(response.Header.Values("Content-Type")) != 1 || len(response.Header.Values("Cache-Control")) != 1 ||
		response.Header.Get("Cache-Control") != "no-store" || len(response.Header.Values("Content-Encoding")) != 0 ||
		response.ContentLength > 4096 {
		check.reach(owneradmission.AuthorityFormat)
		return result, owneradmission.ErrAuthorityUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil || probe.Err() != nil {
		check.fail(err)
		return result, classify(ctx)
	}
	if len(data) > 4096 {
		check.reach(owneradmission.AuthorityFormat)
		return result, classify(ctx)
	}
	result, err = decision(data, expected, checkID)
	if probe.Err() != nil {
		return authority.Decision{}, classify(ctx)
	}
	if errors.Is(err, owneradmission.ErrAuthorityUnavailable) {
		check.reach(owneradmission.AuthorityFormat)
	}
	return result, err
}

func classify(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return owneradmission.ErrAuthorityUnavailable
}

func validExpected(e authority.Expected) bool {
	return e.Profile.Valid() && len(e.Token) > 0 && len(e.Token) <= 4096 && positiveID(e.Subject) && actorPattern.MatchString(e.Actor) &&
		e.Issuer != "" && e.JTI != "" && e.IssuedAt > 0 && e.NotBefore == e.IssuedAt &&
		e.ExpiresAt > e.IssuedAt && e.ExpiresAt-e.IssuedAt <= 60
}
