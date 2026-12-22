package subtreedelete_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/http/subtreedelete"
)

const serviceCredential = "abcdefghijklmnopqrstuv0123456789ABCDEFGHIJK"
const traceID = "12345678901234567890123456789012"

func serveSession(t *testing.T, receipt sessiondelete.Receipt, fail error) *httptest.Server {
	t.Helper()
	handler, err := subtreedelete.NewImportSession(func(_ context.Context, _ owneradmission.Request, decode func() (sessiondelete.Input, error)) (sessiondelete.Receipt, error) {
		input, err := decode()
		if err != nil {
			return sessiondelete.Receipt{}, err
		}
		if input != (sessiondelete.Input{SessionID: 101, Key: "session-delete"}) {
			t.Errorf("decoded input: %+v", input)
		}
		return receipt, fail
	}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	return server
}

func requestSession(t *testing.T, server *httptest.Server) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, server.URL+"/internal/trading-review/v1/import-sessions/101", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+serviceCredential)
	req.Header.Set("X-RefInvest-User-Delegation", "delegation")
	req.Header.Set("Idempotency-Key", "session-delete")
	req.Header.Set("Traceparent", "00-"+traceID+"-1234567890123456-01")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var fields map[string]any
	if err := json.NewDecoder(res.Body).Decode(&fields); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, fields
}

func sessionReceipt(scope string) sessiondelete.Receipt {
	at := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	return sessiondelete.Receipt{
		ID: 9223372036854775805, SessionID: 101, RequestedScope: scope, Generation: 5, State: "REQUESTED",
		Affected:    sessiondelete.AffectedResources{ImportSessions: 1, Artifacts: 2, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"},
		RequestedAt: at, RevokedAt: at, UpdatedAt: at, BackupPurgeDueAt: at.AddDate(0, 0, 30),
	}
}

func TestSessionResponseKeepsTheStoredScopeSpelling(t *testing.T) {
	for _, scope := range []string{"IMPORT_SESSION_SUBTREE", "IMPORT_SUBTREE"} {
		status, body := requestSession(t, serveSession(t, sessionReceipt(scope), nil))
		if status != 202 || len(body) != 18 || body["targetType"] != "TRADING_IMPORT_SESSION" || body["targetId"] != "101" ||
			body["requestedScope"] != scope || body["backupPurgeDueAt"] != "2027-01-19T03:00:00Z" {
			t.Fatalf("unexpected response for %s: %d %+v", scope, status, body)
		}
	}
	for _, scope := range []string{"", "BOOK_SUBTREE"} {
		if status, body := requestSession(t, serveSession(t, sessionReceipt(scope), nil)); status != 500 || body["code"] != "INTERNAL_ERROR" {
			t.Fatalf("scope %q was published: %d %+v", scope, status, body)
		}
	}
}

func TestSessionErrorsFollowTheAdr100Table(t *testing.T) {
	for _, tc := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{errors.Join(sessiondelete.ErrOutcomeUnknown, errors.New("commit")), 503, "DELETE_IMPORT_SESSION_OUTCOME_UNKNOWN", true},
		{context.DeadlineExceeded, 504, "REQUEST_DEADLINE_EXCEEDED", true},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{sessiondelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{sessiondelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{sessiondelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{sessiondelete.ErrInvalidArgument, 400, "REQUEST_INVALID", false},
		{sessiondelete.ErrInvalidKey, 400, "IDEMPOTENCY_KEY_INVALID", false},
		{sessiondelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{sessiondelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{sessiondelete.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{sessiondelete.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{sessiondelete.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{sessiondelete.ErrIDRequired, 500, "INTERNAL_ERROR", false},
	} {
		status, body := requestSession(t, serveSession(t, sessiondelete.Receipt{}, tc.err))
		if status != tc.status || len(body) != 4 || body["code"] != tc.code || body["retryable"] != tc.retryable || body["traceId"] != traceID {
			t.Fatalf("%v: %d %+v", tc.err, status, body)
		}
	}
}
