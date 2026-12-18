package normalization

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/compute"
)

func create() compute.NormalizationCreate {
	grant := func(id int64, role, uri string) artifactgrant.Grant {
		return artifactgrant.Grant{AccessURI: uri, ExpiresAt: time.Date(2026, 12, 18, 10, 5, 0, 0, time.UTC),
			Artifact: artifactgrant.Artifact{ID: id, Role: role, SHA256: strings.Repeat("a", 64), ByteSize: 4, ContentType: "text/csv"}}
	}
	return compute.NormalizationCreate{
		ComputeKey: "compute-key", DispatchID: "dispatch", RunID: "run", SessionID: 101, DeletionGeneration: 2,
		AttemptToken: "attempt", InputFingerprint: "fingerprint", ResultSchemaVersion: "schema",
		ResultHashSpecification: "hash", RetryPolicyVersion: "retry",
		Identity: json.RawMessage(`{"a": 1}`), InstrumentTerms: json.RawMessage(`[]`), DeliveryPolicy: json.RawMessage(`{}`),
		Grants: []artifactgrant.Grant{grant(800, "TRADE_HISTORY", "https://go/one"), grant(801, "POSITION_HISTORY", "https://go/two")},
	}
}

func client(t *testing.T, server *httptest.Server, credential func(context.Context) (string, error)) *Client {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	if credential == nil {
		credential = func(context.Context) (string, error) { return "key", nil }
	}
	c, err := New(Options{Origin: server.URL, RootCAs: pool, Credential: credential, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

const acceptance = `{"jobId":"job-1","coreLogicalJobId":"dispatch","coreNormalizationRunId":"run",` +
	`"resultSchemaVersion":"schema","resultHashSpecificationVersion":"hash","status":"PENDING"}`

func TestSubmitSendsTheComputeContract(t *testing.T) {
	var body map[string]any
	var header http.Header
	var method, path string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, header = r.Method, r.URL.Path, r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, acceptance)
	}))
	defer server.Close()

	got := client(t, server, nil).Submit(t.Context(), create())
	if got.Outcome != compute.SubmitAccepted || got.JobID != "job-1" {
		t.Fatal(got)
	}
	if method != http.MethodPost || path != "/trading-review/normalization-jobs" ||
		header.Get("Idempotency-Key") != "compute-key" || header.Get("X-Internal-Api-Key") != "key" {
		t.Fatal(method, path)
	}
	for _, field := range []string{"coreLogicalJobId", "coreNormalizationRunId", "coreImportSessionId", "inputIdentity",
		"artifactAccessGrants", "pinnedInstrumentTerms", "expectedInputSetHash", "resultDeliveryPolicy",
		"resultSchemaVersion", "resultHashSpecificationVersion", "retryPolicyVersion", "deletionGeneration", "attemptToken"} {
		if _, ok := body[field]; !ok {
			t.Error("missing", field)
		}
	}
	// Compute forbids unknown fields, so the body holds exactly these.
	if len(body) != 13 || body["coreImportSessionId"] != "101" {
		t.Fatal(len(body), body["coreImportSessionId"])
	}
	grant := body["artifactAccessGrants"].([]any)[0].(map[string]any)
	if len(grant) != 7 || grant["coreArtifactId"] != "800" || grant["expiresAt"] != "2026-12-18T10:05:00Z" {
		t.Fatal(grant)
	}
}

func TestSubmitClassifiesEveryReply(t *testing.T) {
	type reply struct {
		status      int
		body, retry string
		want        compute.SubmitOutcome
		code        string
		retryAfter  time.Duration
	}
	capacity := `{"code":"TRADING_REVIEW_CAPACITY_EXCEEDED"}`
	for name, tc := range map[string]reply{
		"capacity":           {503, capacity, "7", compute.SubmitNotStored, "", 7 * time.Second},
		"capacity no header": {503, capacity, "", compute.SubmitUnknown, "", 0},
		"other 503":          {503, `{"code":"OTHER"}`, "7", compute.SubmitUnknown, "", 0},
		"rate limited":       {429, capacity, "7", compute.SubmitUnknown, "", 0},
		"server error":       {500, `{}`, "", compute.SubmitUnknown, "", 0},
		"unreadable accept":  {202, `not json`, "", compute.SubmitUnknown, "", 0},
		"other dispatch":     {202, strings.Replace(acceptance, `"dispatch"`, `"other"`, 1), "", compute.SubmitRejected, "INTERNAL_REQUEST_CONTRACT_INVALID", 0},
		"other pin":          {202, strings.Replace(acceptance, `"hash"`, `"other"`, 1), "", compute.SubmitRejected, "RESULT_VERSION_PIN_MISMATCH", 0},
		"identity conflict":  {409, `{"code":"ARTIFACT_IDENTITY_CONFLICT"}`, "", compute.SubmitRejected, "ARTIFACT_IDENTITY_CONFLICT", 0},
		"run deleted":        {409, `{"code":"RUN_DELETED"}`, "", compute.SubmitRejected, "RUN_DELETED", 0},
		"other conflict":     {409, `{"code":"x"}`, "", compute.SubmitRejected, "IDEMPOTENCY_PAYLOAD_CONFLICT", 0},
		"unauthorized":       {401, `{}`, "", compute.SubmitRejected, "INTERNAL_AUTHENTICATION_FAILED", 0},
		"stale grant":        {422, `{"code":"ARTIFACT_REFERENCE_EXPIRED"}`, "", compute.SubmitNotStored, "", 0},
		"invalid":            {422, `{}`, "", compute.SubmitRejected, "INTERNAL_REQUEST_CONTRACT_INVALID", 0},
		"redirect not taken": {307, `{}`, "", compute.SubmitRejected, "INTERNAL_REQUEST_CONTRACT_INVALID", 0},
	} {
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if tc.retry != "" {
				w.Header().Set("Retry-After", tc.retry)
			}
			if tc.status == 307 {
				w.Header().Set("Location", "/elsewhere")
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		got := client(t, server, nil).Submit(t.Context(), create())
		server.Close()
		if got.Outcome != tc.want || got.Code != tc.code || got.RetryAfter != tc.retryAfter || calls.Load() != 1 {
			t.Errorf("%s: %+v after %d calls", name, got, calls.Load())
		}
	}
}

func TestSubmitSeparatesNeverSentFromLostReply(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()

	lost := client(t, server, nil).Submit(t.Context(), create())
	if lost.Outcome != compute.SubmitUnknown || calls.Load() != 1 {
		t.Fatal(lost, calls.Load())
	}

	unsent := client(t, server, func(context.Context) (string, error) { return "", errors.New("no key") }).Submit(t.Context(), create())
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	stopped := client(t, server, nil).Submit(cancelled, create())
	broken := create()
	broken.Identity = json.RawMessage(`{`)
	malformed := client(t, server, nil).Submit(t.Context(), broken)
	for name, got := range map[string]compute.Submission{"credential": unsent, "cancelled": stopped, "malformed": malformed} {
		if got.Outcome != compute.SubmitNotSent {
			t.Error(name, got)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("an unsent create reached Compute")
	}
}

func TestNewRequiresATLSOrigin(t *testing.T) {
	credential := func(context.Context) (string, error) { return "key", nil }
	for _, origin := range []string{"", "http://compute", "https://user@compute", "https://compute/path", "https://compute?x=1"} {
		if _, err := New(Options{Origin: origin, Credential: credential, Timeout: time.Second}); !errors.Is(err, ErrConfig) {
			t.Error("accepted", origin)
		}
	}
}
