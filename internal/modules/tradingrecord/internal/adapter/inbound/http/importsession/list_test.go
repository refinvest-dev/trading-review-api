package importsession

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	query "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
)

func TestListResponseChecksExactBudgetAndPreservesInt64Total(t *testing.T) {
	view := query.SessionView{
		ID: "9007199254740993", TradingBookID: "7", CreatedAt: time.Unix(42, 0),
		DeclaredPositionMode: "ONE_WAY", EvidenceRetention: "BOOK_LIFECYCLE", Status: "RECEIVED",
		SourceTimezone: "UTC", ReviewTimezone: "UTC", DataPolicyVersion: "v1",
		RetentionPolicy: "v1", MaskingPolicyVersion: "v1", DeletionPolicyVersion: "v1", Versions: json.RawMessage(`{}`),
	}
	input := owneradmission.ImportSessionListQuery{BookID: "7", Size: 1}
	page := query.Page{Items: []query.SessionView{view}, Total: 9007199254740995, Size: 1}
	part, err := encodeSessionPage(t.Context(), page, input, 8192)
	if err != nil {
		t.Fatal(err)
	}
	exact, err := encodeSessionPage(t.Context(), page, input, part.length)
	if err != nil {
		t.Fatal("exact limit rejected", err)
	}
	var buf bytes.Buffer
	exact.write(t.Context(), &buf)
	if buf.Len() != part.length || !json.Valid(buf.Bytes()) || !bytes.Contains(buf.Bytes(), []byte(`"total":9007199254740995`)) {
		t.Fatal("incorrect Content-Length or lossy total")
	}
	if _, err := encodeSessionPage(t.Context(), page, input, part.length-1); !errors.Is(err, query.ErrUnavailable) {
		t.Fatal("page exceeded the exact limit", err)
	}
	page.Items[0].TradingBookID = "8"
	if _, err := encodeSessionPage(t.Context(), page, input, part.length); !errors.Is(err, query.ErrIntegrity) {
		t.Fatal("cross-Book item was accepted", err)
	}
}

type pausedListWriter struct {
	*httptest.ResponseRecorder
	writing chan struct{}
	release chan struct{}
}

func (w *pausedListWriter) Write(data []byte) (int, error) {
	if w.writing != nil {
		close(w.writing)
		w.writing = nil
		<-w.release
	}
	return w.ResponseRecorder.Write(data)
}

func TestListSlotCoversTheResponseWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, err := NewList(func(
			_ context.Context, _ owneradmission.Request, decode func() (owneradmission.ImportSessionListQuery, error),
		) (query.Page, error) {
			in, err := decode()
			return query.Page{Items: []query.SessionView{}, Page: in.Page, Size: in.Size}, err
		}, time.Second, 1, 4096)
		if err != nil {
			t.Fatal(err)
		}

		request := func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "https://list.invalid/internal/trading-review/v1/books/7/imports", nil)
			r.TLS.HandshakeComplete = true
			r.TLS.Version = tls.VersionTLS13
			r.Header.Set("Authorization", "Bearer fixture")
			r.Header.Set("X-RefInvest-User-Delegation", "fixture")
			return r
		}
		writing := make(chan struct{})
		release := make(chan struct{})
		first := &pausedListWriter{ResponseRecorder: httptest.NewRecorder(), writing: writing, release: release}
		go h.ServeHTTP(first, request())
		<-writing

		second := httptest.NewRecorder()
		h.ServeHTTP(second, request())
		close(release)
		synctest.Wait()
		if first.Code != 200 || second.Code != 503 {
			t.Fatalf("first = %d, overlapping request = %d", first.Code, second.Code)
		}
		third := httptest.NewRecorder()
		h.ServeHTTP(third, request())
		if third.Code != 200 {
			t.Fatal("slot was not released after writing")
		}
	})
}
