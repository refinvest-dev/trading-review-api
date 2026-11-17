// Package authority is an isolated transport experiment for the unadopted authority contract.
// It does not verify JWT signatures and must not be used by production runtime.
package authority

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

const Path = "/internal/trading-review/v1/delegations/check"

const Audience = "refinvest:trading-review:owner-query:v1"

const Scope = "trading-review:owner:read"

const MaxReplyBytes = 4096

var (
	ErrConfig         = errors.New("invalid authority experiment configuration")
	ErrUnavailable    = errors.New("authority unavailable")
	ErrDenied         = errors.New("member access denied")
	actorPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
)

type Options struct {
	Endpoint  string
	Transport *http.Transport
	// Trusted snapshot getter: return promptly, honor Context, do not panic or perform unbounded I/O.
	Credential func(context.Context) (string, error)
	Timeout    time.Duration
}

type Client struct {
	endpoint   string
	http       *http.Client
	transport  *http.Transport
	credential func(context.Context) (string, error)
}

// Expected comes from an already validated inbound service identity and signed delegation.
// Public Go fields are not proof that validation occurred. This client does not perform it.
type Expected struct {
	Delegation string `json:"delegation"`
	Subject    string `json:"sub"`
	Actor      string `json:"actor"`
	Issuer     string `json:"iss"`
	Audience   string `json:"aud"`
	Scope      string `json:"scope"`
	JTI        string `json:"jti"`
	ExpiresAt  int64  `json:"exp"`
}

type Decision struct{ MemberID, PolicyRevision string }

type request struct {
	Delegation    string `json:"delegation"`
	ExpectedActor string `json:"expectedActor"`
	CheckID       string `json:"checkId"`
}

type reply struct {
	Active         *bool  `json:"active"`
	CheckID        string `json:"checkId"`
	TokenSHA256    string `json:"tokenSha256"`
	CheckedAt      string `json:"checkedAt"`
	Subject        string `json:"sub,omitempty"`
	Actor          string `json:"actor,omitempty"`
	Issuer         string `json:"iss,omitempty"`
	Audience       string `json:"aud,omitempty"`
	Scope          string `json:"scope,omitempty"`
	JTI            string `json:"jti,omitempty"`
	ExpiresAt      *int64 `json:"exp,omitempty"`
	PolicyRevision string `json:"policyRevision,omitempty"`
	present        int
}

func New(options Options) (*Client, error) {
	endpoint, err := url.Parse(options.Endpoint)
	if err != nil ||
		endpoint.Scheme != "https" ||
		endpoint.Hostname() == "" ||
		endpoint.User != nil ||
		endpoint.RawQuery != "" ||
		endpoint.Fragment != "" ||
		endpoint.EscapedPath() != Path ||
		endpoint.ForceQuery {
		return nil, ErrConfig
	}

	if options.Credential == nil || options.Timeout <= 0 || options.Timeout > 2*time.Second {
		return nil, ErrConfig
	}

	base := options.Transport
	if base == nil {
		var ok bool
		base, ok = http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, ErrConfig
		}
	}

	transport := base.Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	transport.MaxConnsPerHost = 4
	transport.MaxIdleConnsPerHost = 4
	transport.MaxResponseHeaderBytes = 4096
	transport.ResponseHeaderTimeout = options.Timeout
	transport.TLSHandshakeTimeout = options.Timeout
	config := transport.TLSClientConfig
	if config == nil {
		config = &tls.Config{}
	}

	config = config.Clone()
	if config.InsecureSkipVerify ||
		(config.ServerName != "" &&
			config.ServerName != endpoint.Hostname()) ||
		(config.MaxVersion != 0 &&
			config.MaxVersion < tls.VersionTLS12) {
		return nil, ErrConfig
	}
	if config.MinVersion < tls.VersionTLS12 {
		config.MinVersion = tls.VersionTLS12
	}
	if config.RootCAs != nil {
		config.RootCAs = config.RootCAs.Clone()
	}

	transport.TLSClientConfig = config
	return &Client{
		endpoint:   endpoint.String(),
		credential: options.Credential,
		transport:  transport,
		http: &http.Client{
			Transport:     transport,
			Timeout:       options.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Close releases idle connections after callers have joined. No background retry/cache is created.
func (c *Client) Close() {
	if c != nil && c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

func positiveID(value string) bool {
	number, err := strconv.ParseInt(value, 10, 64)
	return err == nil && number > 0 && strconv.FormatInt(number, 10) == value
}

func validExpected(expected Expected) bool {
	return len(expected.Delegation) > 0 && len(expected.Delegation) <= 4096 && positiveID(expected.Subject) && actorPattern.MatchString(expected.Actor) &&
		expected.Issuer != "" && expected.Audience == Audience && expected.Scope == Scope && expected.JTI != "" && expected.ExpiresAt > 0
}

func strictReply(data []byte) (reply, error) {
	// Reject duplicate top-level fields before typed decoding. Reply fields are flat.
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return reply{}, ErrUnavailable
	}

	seen := map[string]bool{}
	allowed := map[string]bool{
		"active":         true,
		"checkId":        true,
		"tokenSha256":    true,
		"checkedAt":      true,
		"sub":            true,
		"actor":          true,
		"iss":            true,
		"aud":            true,
		"scope":          true,
		"jti":            true,
		"exp":            true,
		"policyRevision": true,
	}

	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return reply{}, ErrUnavailable
		}

		name, ok := key.(string)
		if !ok || seen[name] || !allowed[name] {
			return reply{}, ErrUnavailable
		}

		seen[name] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return reply{}, ErrUnavailable
		}
	}

	if _, err = decoder.Token(); err != nil {
		return reply{}, ErrUnavailable
	}

	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return reply{}, ErrUnavailable
	}

	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var result reply
	if decoder.Decode(&result) != nil {
		return reply{}, ErrUnavailable
	}

	result.present = len(seen)
	return result, nil
}

func (c *Client) Check(ctx context.Context, expected Expected) (decision Decision, err error) {
	// A response/validation result can race caller cancellation even when Do succeeds.
	// Classify at the method boundary; never retain an allow after known cancellation.
	defer func() {
		if parentErr := ctx.Err(); parentErr != nil {
			decision, err = Decision{}, parentErr
		}
	}()

	if c == nil || c.http == nil || !validExpected(expected) {
		return Decision{}, ErrUnavailable
	}

	if err := ctx.Err(); err != nil {
		return Decision{}, err
	}
	// The trusted getter must cooperate; Context cannot forcibly stop an arbitrary callback.
	probe, cancel := context.WithTimeout(ctx, c.http.Timeout)
	defer cancel()

	credential, err := c.credential(probe)
	if err != nil {
		return Decision{}, classifyContext(ctx)
	}

	if !credentialPattern.MatchString(credential) {
		return Decision{}, ErrUnavailable
	}

	if err = probe.Err(); err != nil {
		return Decision{}, classifyContext(ctx)
	}

	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return Decision{}, ErrUnavailable
	}

	checkID := hex.EncodeToString(nonce[:])
	body, err := json.Marshal(request{
		Delegation:    expected.Delegation,
		ExpectedActor: expected.Actor,
		CheckID:       checkID,
	})
	if err != nil {
		return Decision{}, ErrUnavailable
	}

	req, err := http.NewRequestWithContext(probe, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Decision{}, ErrUnavailable
	}

	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	response, err := c.http.Do(req)
	if err != nil {
		return Decision{}, classifyContext(ctx)
	}
	defer response.Body.Close()

	media, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK ||
		err != nil ||
		media != "application/json" ||
		len(response.Header.Values("Content-Type")) != 1 ||
		response.Header.Get("Cache-Control") != "no-store" ||
		len(response.Header.Values("Cache-Control")) != 1 ||
		response.Header.Get("Content-Encoding") != "" ||
		response.ContentLength > MaxReplyBytes {
		return Decision{}, ErrUnavailable
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, MaxReplyBytes+1))
	if err != nil {
		return Decision{}, classifyContext(ctx)
	}

	if len(data) > MaxReplyBytes {
		return Decision{}, ErrUnavailable
	}

	result, err := strictReply(data)
	if err != nil {
		return Decision{}, err
	}

	sum := sha256.Sum256([]byte(expected.Delegation))
	checkedAt, err := time.Parse(time.RFC3339Nano, result.CheckedAt)
	if err != nil ||
		result.Active == nil ||
		result.CheckID != checkID ||
		result.TokenSHA256 != hex.EncodeToString(sum[:]) {
		return Decision{}, ErrUnavailable
	}

	_, offset := checkedAt.Zone()
	if offset != 0 {
		return Decision{}, ErrUnavailable
	}

	if err := probe.Err(); err != nil {
		return Decision{}, classifyContext(ctx)
	}

	if !*result.Active {
		if result.present != 4 {
			return Decision{}, ErrUnavailable
		}

		return Decision{}, ErrDenied
	}
	if result.Subject != expected.Subject ||
		result.Actor != expected.Actor ||
		result.Issuer != expected.Issuer ||
		result.Audience != expected.Audience ||
		result.Scope != expected.Scope ||
		result.JTI != expected.JTI ||
		result.ExpiresAt == nil ||
		*result.ExpiresAt != expected.ExpiresAt ||
		!positiveID(result.PolicyRevision) {
		return Decision{}, ErrUnavailable
	}

	if err := probe.Err(); err != nil {
		return Decision{}, classifyContext(ctx)
	}

	return Decision{MemberID: result.Subject, PolicyRevision: result.PolicyRevision}, nil
}

func classifyContext(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}

	return ErrUnavailable
}
