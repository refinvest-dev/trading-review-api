package compute

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

const revision = "00000000-0000-4000-8000-000000000501"

// The identity of a deletion, and a receipt that echoes it.
var command = bookdelete.AnalysisRuntimeDeletion{
	RequestID: 9223372036854775805, Generation: 3,
	Target: bookdelete.AnalysisRuntimeTarget{RunID: 9007199254750001, RevisionID: revision},
}

const echo = `"coreAnalysisRunId":"9007199254750001","ledgerRevisionId":"` + revision + `",` +
	`"deletionRequestId":"9223372036854775805","deletionGeneration":3,`

const (
	absent  = `{` + echo + `"state":"ABSENT","verifiedAbsentAt":"2026-12-24T01:02:03.456789+00:00","retryAfterSeconds":null}`
	pending = `{` + echo + `"state":"PENDING","verifiedAbsentAt":null,"retryAfterSeconds":5}`
)

func serve(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	client, err := New(Options{
		Origin: server.URL, RootCAs: roots, Timeout: 3 * time.Second,
		Credential: func(context.Context) (string, error) { return "fixture-api-key", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	return client
}

func reply(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

func TestClientSendsTheContractRequest(t *testing.T) {
	var answer atomic.Value
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		want := `{"ledgerRevisionId":"` + revision + `","deletionRequestId":"9223372036854775805","deletionGeneration":3}`
		if r.Method != http.MethodPut || r.URL.Path != "/trading-review/analytics-runs/9007199254750001/deletion" ||
			r.Header.Get("X-Internal-Api-Key") != "fixture-api-key" || string(body) != want {
			t.Errorf("request %s %s %s", r.Method, r.URL.Path, body)
		}
		reply(w, answer.Load().(string))
	})

	answer.Store(absent)
	got, err := client.Purge(t.Context(), command)
	if err != nil || !got.Valid() || got.VerifiedAbsentAt.IsZero() {
		t.Fatal(got, err)
	}
	answer.Store(pending)
	got, err = client.Purge(t.Context(), command)
	if err != nil || !got.Valid() || !got.VerifiedAbsentAt.IsZero() || got.RetryAfter != 5*time.Second {
		t.Fatal(got, err)
	}
}

func TestClientRejectsNonEvidence(t *testing.T) {
	without := func(body, old, new string) string {
		if !strings.Contains(body, old) {
			t.Fatal("fixture", old)
		}
		return strings.Replace(body, old, new, 1)
	}
	cases := map[string]struct {
		status int
		body   string
		want   error
	}{
		"not found":   {http.StatusNotFound, "", bookdelete.ErrAnalysisRuntimeUnavailable},
		"unavailable": {http.StatusServiceUnavailable, "", bookdelete.ErrAnalysisRuntimeUnavailable},
		"redirect":    {http.StatusTemporaryRedirect, "", bookdelete.ErrAnalysisRuntimeUnavailable},
		"conflict":    {http.StatusConflict, "", bookdelete.ErrAnalysisRuntimeConflict},
		"oversized":   {200, strings.Repeat(" ", maxReplyBytes) + absent, bookdelete.ErrAnalysisRuntimeReceipt},
		"other Run":   {200, without(absent, "9007199254750001", "1"), bookdelete.ErrAnalysisRuntimeReceipt},
		"other input": {200, without(absent, revision, "other"), bookdelete.ErrAnalysisRuntimeReceipt},
		"other request": {200, without(absent, "9223372036854775805", "1"),
			bookdelete.ErrAnalysisRuntimeReceipt},
		"other generation": {200, without(absent, `"deletionGeneration":3`, `"deletionGeneration":4`),
			bookdelete.ErrAnalysisRuntimeReceipt},
		"absent without a time": {200, without(absent, `"2026-12-24T01:02:03.456789+00:00"`, `null`),
			bookdelete.ErrAnalysisRuntimeReceipt},
		"pending without a delay": {200, without(pending, `"retryAfterSeconds":5`, `"retryAfterSeconds":null`),
			bookdelete.ErrAnalysisRuntimeReceipt},
		"pending too long": {200, without(pending, `"retryAfterSeconds":5`, `"retryAfterSeconds":61`),
			bookdelete.ErrAnalysisRuntimeReceipt},
		"unknown state": {200, without(absent, "ABSENT", "GONE"), bookdelete.ErrAnalysisRuntimeReceipt},
		"extra field":   {200, without(absent, `{`, `{"jobId":"1",`), bookdelete.ErrAnalysisRuntimeReceipt},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			client := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/redirect")
				}
				if tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					return
				}
				reply(w, tc.body)
			})

			got, err := client.Purge(t.Context(), command)
			if !errors.Is(err, tc.want) || got.Valid() || calls.Load() != 1 {
				t.Fatal(got, err, calls.Load())
			}
		})
	}
}
