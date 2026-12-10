package deletion

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
)

func TestClientRejectsNonEvidenceAndDoesNotFollowRedirects(t *testing.T) {
	var scenario atomic.Int32
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/redirect" {
			t.Error("Compute redirect was followed")
			w.WriteHeader(http.StatusOK)
			return
		}
		switch scenario.Load() {
		case 0:
			w.WriteHeader(http.StatusNotFound)
		case 1:
			w.WriteHeader(http.StatusConflict)
		case 2:
			w.Header().Set("Location", "/redirect")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case 3:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Repeat(" ", maxReplyBytes) + match))
		}
	}))
	defer server.Close()

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	client, err := New(Options{
		Origin: server.URL, RootCAs: roots, Timeout: 3 * time.Second,
		Credential: func(context.Context) (string, error) { return "fixture-api-key", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	command := bookdelete.NormalizationDeletion{RequestID: 9223372036854775805, Generation: 1,
		Target: bookdelete.NormalizationTarget{RunID: run, SessionID: 101, SourceDeletionGeneration: 2}}
	expected := []error{bookdelete.ErrNormalizationUnavailable, bookdelete.ErrNormalizationConflict,
		bookdelete.ErrNormalizationUnavailable, bookdelete.ErrNormalizationReceipt}
	for i, want := range expected {
		scenario.Store(int32(i))
		if result, err := client.Purge(t.Context(), command); !errors.Is(err, want) || result.Valid() {
			t.Fatalf("non-evidence case %d: got %+v, %v, want %v", i, result, err, want)
		}
	}
	if requests.Load() != int32(len(expected)) {
		t.Fatalf("unexpected number of HTTP calls: %d", requests.Load())
	}
}
