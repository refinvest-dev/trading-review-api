package rawdelete_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/deletion/internal/adapter/http/rawdelete"
)

const serviceCredential = "abcdefghijklmnopqrstuv0123456789ABCDEFGHIJK"
const traceID = "12345678901234567890123456789012"

type admitCall struct {
	input   artifactdelete.Input
	decoded bool
	err     error
}

func serve(t *testing.T, receipt artifactdelete.Receipt, fail error) (*httptest.Server, *admitCall) {
	t.Helper()
	call := &admitCall{}
	handler, err := rawdelete.New(func(_ context.Context, request owneradmission.Request, decode func() (artifactdelete.Input, error)) (artifactdelete.Receipt, error) {
		if request.ServiceCredential != serviceCredential || request.Delegation != "delegation" {
			t.Error("credentials were not forwarded unchanged")
		}
		call.input, call.err = decode()
		call.decoded = call.err == nil
		if call.err != nil {
			return artifactdelete.Receipt{}, call.err
		}
		return receipt, fail
	}, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rawdelete.Matches(r) {
			handler.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	return server, call
}

func requestRaw(t *testing.T, server *httptest.Server, target string, body io.Reader, change func(*http.Request)) (int, map[string]any, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, server.URL+"/internal/trading-review/v1/source-artifacts/"+target, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+serviceCredential)
	req.Header.Set("X-RefInvest-User-Delegation", "delegation")
	req.Header.Set("Idempotency-Key", "raw-delete")
	req.Header.Set("Traceparent", "00-"+traceID+"-1234567890123456-01")
	if change != nil {
		change(req)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var fields map[string]any
	if err := json.NewDecoder(res.Body).Decode(&fields); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, fields, res.Header
}

func receipt(state string, components ...string) artifactdelete.Receipt {
	at := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	return artifactdelete.Receipt{
		ID: 9223372036854775805, ArtifactID: 201, Generation: 5, State: state,
		Affected:    artifactdelete.AffectedResources{Artifacts: 1, SnapshotStatus: "REQUEST_TIME_SNAPSHOT"},
		RequestedAt: at, RevokedAt: at, UpdatedAt: at, VerifiedComponents: components,
	}
}

func TestAcceptedResponseIsTheRawOnlyDeletionRequest(t *testing.T) {
	server, call := serve(t, receipt("REQUESTED"), nil)
	status, body, header := requestRaw(t, server, "201", nil, nil)
	if status != 202 || header.Get("Cache-Control") != "no-store" || header.Get("Content-Type") != "application/json" {
		t.Fatalf("unexpected status or headers: %d %v", status, header)
	}
	if call.input != (artifactdelete.Input{ArtifactID: 201, Key: "raw-delete"}) {
		t.Fatalf("decoded input: %+v", call.input)
	}
	counts, _ := body["affectedResources"].(map[string]any)
	if len(body) != 17 || body["id"] != "9223372036854775805" || body["targetType"] != "TRADING_SOURCE_ARTIFACT" ||
		body["targetId"] != "201" || body["requestedScope"] != "RAW_ONLY" || body["state"] != "REQUESTED" ||
		counts["artifacts"] != float64(1) || counts["books"] != float64(0) || counts["snapshotStatus"] != "REQUEST_TIME_SNAPSHOT" ||
		body["primaryPurgeStatus"] != "NOT_APPLICABLE" || body["backupPurgeStatus"] != "NOT_APPLICABLE" ||
		body["objectPurgeStatus"] != "NOT_STARTED" || body["computeRuntimePurgeStatus"] != "NOT_STARTED" ||
		body["retryable"] != true || body["startedAt"] != nil || body["completedAt"] != nil || body["failure"] != nil {
		t.Fatalf("unexpected response: %+v", body)
	}
	if _, present := body["backupPurgeDueAt"]; present {
		t.Fatal("a source artifact has no backup purge deadline")
	}
	if body["revokedAt"] != "2026-12-17T03:00:00Z" {
		t.Fatalf("timestamps must be UTC: %v", body["revokedAt"])
	}
}

func TestProgressComesOnlyFromVerifiedComponents(t *testing.T) {
	done := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	completed := receipt("COMPLETED", "RAW_OBJECTS", "RAW_KEYS", "TEMPORARY_COPIES", "COMPUTE_RUNTIME")
	completed.CompletedAt = &done
	failure := "DELETION_PARTIALLY_COMPLETED"
	failed := receipt("FAILED", "COMPUTE_RUNTIME", "RAW_OBJECTS")
	failed.FailureCode = &failure
	for _, tc := range []struct {
		name                     string
		receipt                  artifactdelete.Receipt
		objects, compute, retire string
		retryable                bool
	}{
		{"purging", receipt("PURGING_OBJECTS", "RAW_OBJECTS", "RAW_KEYS"), "IN_PROGRESS", "IN_PROGRESS", "", true},
		{"compute first", receipt("PURGING_OBJECTS", "COMPUTE_RUNTIME"), "IN_PROGRESS", "COMPLETED", "", true},
		{"completed", completed, "COMPLETED", "COMPLETED", "", false},
		{"failed", failed, "FAILED", "COMPLETED", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := serve(t, tc.receipt, nil)
			status, body, _ := requestRaw(t, server, "201", nil, nil)
			if status != 202 || body["objectPurgeStatus"] != tc.objects || body["computeRuntimePurgeStatus"] != tc.compute ||
				body["retryable"] != tc.retryable {
				t.Fatalf("unexpected progress: %d %+v", status, body)
			}
		})
	}
	server, _ := serve(t, failed, nil)
	_, body, _ := requestRaw(t, server, "201", nil, nil)
	if f, _ := body["failure"].(map[string]any); f["code"] != "DELETION_PARTIALLY_COMPLETED" || f["retryable"] != false {
		t.Fatalf("failure projection: %+v", body["failure"])
	}
}

func TestLegacyPartialReceiptKeepsItsStatus(t *testing.T) {
	legacy := receipt("PURGING_OBJECTS")
	legacy.Affected.SnapshotStatus = "LEGACY_PARTIAL"
	server, _ := serve(t, legacy, nil)
	status, body, _ := requestRaw(t, server, "201", nil, nil)
	if counts, _ := body["affectedResources"].(map[string]any); status != 202 || counts["snapshotStatus"] != "LEGACY_PARTIAL" {
		t.Fatalf("legacy status was rewritten: %d %+v", status, body)
	}
}

func TestStrictInputIsRejectedBeforeAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, target, code string
		body               io.Reader
		change             func(*http.Request)
	}{
		{"leading zero", "0201", "REQUEST_INVALID", nil, nil},
		{"past int64", "9223372036854775808", "REQUEST_INVALID", nil, nil},
		{"zero", "0", "REQUEST_INVALID", nil, nil},
		{"negative", "-1", "REQUEST_INVALID", nil, nil},
		{"encoded", "%32%30%31", "REQUEST_INVALID", nil, nil},
		{"query", "201?owner=1", "REQUEST_INVALID", nil, nil},
		{"empty query", "201?", "REQUEST_INVALID", nil, nil},
		{"fragment path", "201%23", "REQUEST_INVALID", nil, nil},
		{"body", "201", "REQUEST_INVALID", strings.NewReader("{}"), nil},
		{"chunked body", "201", "REQUEST_INVALID", strings.NewReader("{}"), func(r *http.Request) { r.ContentLength = -1 }},
		{"content encoding", "201", "REQUEST_INVALID", nil, func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }},
		{"duplicate key", "201", "IDEMPOTENCY_KEY_INVALID", nil, func(r *http.Request) { r.Header.Add("Idempotency-Key", "raw-delete") }},
		{"invalid key", "201", "IDEMPOTENCY_KEY_INVALID", nil, func(r *http.Request) { r.Header.Set("Idempotency-Key", "bad key") }},
		{"long key", "201", "IDEMPOTENCY_KEY_INVALID", nil, func(r *http.Request) { r.Header.Set("Idempotency-Key", strings.Repeat("k", 129)) }},
		{"missing key", "201", "IDEMPOTENCY_KEY_INVALID", nil, func(r *http.Request) { r.Header.Del("Idempotency-Key") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, call := serve(t, receipt("REQUESTED"), nil)
			status, body, _ := requestRaw(t, server, tc.target, tc.body, tc.change)
			if status != 400 || body["code"] != tc.code || body["traceId"] != traceID || body["retryable"] != false || call.decoded {
				t.Fatalf("expected 400 %s before admission, got %d %+v", tc.code, status, body)
			}
		})
	}
}

func TestErrorsFollowTheAdr098Table(t *testing.T) {
	for _, tc := range []struct {
		err       error
		status    int
		code      string
		retryable bool
	}{
		{artifactdelete.ErrOutcomeUnknown, 503, "DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN", true},
		{errors.Join(artifactdelete.ErrOutcomeUnknown, errors.New("commit")), 503, "DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN", true},
		{artifactdelete.ErrConcurrent, 409, "CONCURRENT_MODIFICATION", true},
		{artifactdelete.ErrConflict, 409, "IDEMPOTENCY_PAYLOAD_CONFLICT", false},
		{artifactdelete.ErrNotFound, 404, "RESOURCE_NOT_FOUND", false},
		{artifactdelete.ErrDeleted, 410, "RESOURCE_DELETED", false},
		{artifactdelete.ErrAuthorityDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrMemberDenied, 403, "MEMBER_ACCESS_DENIED", false},
		{owneradmission.ErrForbidden, 403, "CALLER_NOT_ALLOWED", false},
		{artifactdelete.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{owneradmission.ErrAuthorityUnavailable, 503, "AUTHORITY_UNAVAILABLE", true},
		{artifactdelete.ErrUnavailable, 503, "TRADING_REVIEW_UNAVAILABLE", true},
		{owneradmission.ErrService, 401, "SERVICE_AUTHENTICATION_FAILED", false},
		{owneradmission.ErrDelegation, 401, "USER_DELEGATION_INVALID", false},
		{artifactdelete.ErrIntegrity, 500, "INTERNAL_ERROR", false},
		{artifactdelete.ErrIDRequired, 500, "INTERNAL_ERROR", false},
		{errors.New("pq: secret detail"), 500, "INTERNAL_ERROR", false},
	} {
		server, _ := serve(t, artifactdelete.Receipt{}, tc.err)
		status, body, _ := requestRaw(t, server, "201", nil, nil)
		message, _ := body["message"].(string)
		if status != tc.status || body["code"] != tc.code || body["retryable"] != tc.retryable || len(body) != 4 ||
			body["traceId"] != traceID || message == "" || strings.Contains(message, "secret") {
			t.Fatalf("%v: got %d %+v", tc.err, status, body)
		}
	}
	server, _ := serve(t, artifactdelete.Receipt{}, artifactdelete.ErrOutcomeUnknown)
	_, body, _ := requestRaw(t, server, "201", nil, nil)
	if body["message"] != "원본 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 원본으로 다시 시도해 주세요." {
		t.Fatalf("the unknown-outcome message must tell the caller to retry with the same key: %v", body["message"])
	}
}

func TestReceiptForAnotherTargetOrBadStateIsAnIntegrityFailure(t *testing.T) {
	other := receipt("REQUESTED")
	other.ArtifactID = 202
	badState := receipt("PAUSED")
	badSnapshot := receipt("REQUESTED")
	badSnapshot.Affected.SnapshotStatus = "ESTIMATE"
	unknownFailure := receipt("FAILED")
	code := "SOMETHING_ELSE"
	unknownFailure.FailureCode = &code
	for name, bad := range map[string]artifactdelete.Receipt{
		"other target": other, "state": badState, "snapshot": badSnapshot, "failure": unknownFailure,
		"no ID": {ArtifactID: 201},
	} {
		t.Run(name, func(t *testing.T) {
			server, _ := serve(t, bad, nil)
			status, body, _ := requestRaw(t, server, "201", nil, nil)
			if status != 500 || body["code"] != "INTERNAL_ERROR" {
				t.Fatalf("a bad receipt was projected: %d %+v", status, body)
			}
		})
	}
}

func TestPlainHTTPAndCredentialShapeAreRejected(t *testing.T) {
	handler, err := rawdelete.New(func(context.Context, owneradmission.Request, func() (artifactdelete.Input, error)) (artifactdelete.Receipt, error) {
		t.Error("an unauthenticated request reached admission")
		return artifactdelete.Receipt{}, nil
	}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	plain := httptest.NewRequest(http.MethodDelete, "/internal/trading-review/v1/source-artifacts/201", nil)
	plain.Header.Set("Authorization", "Bearer "+serviceCredential)
	plain.Header.Set("X-RefInvest-User-Delegation", "delegation")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, plain)
	if recorder.Code != 401 || !strings.Contains(recorder.Body.String(), "SERVICE_AUTHENTICATION_FAILED") {
		t.Fatalf("a request without TLS was accepted: %d %s", recorder.Code, recorder.Body)
	}

	server, call := serve(t, receipt("REQUESTED"), nil)
	status, body, _ := requestRaw(t, server, "201", nil, func(r *http.Request) { r.Header.Del("X-RefInvest-User-Delegation") })
	if status != 401 || body["code"] != "USER_DELEGATION_INVALID" || call.decoded {
		t.Fatalf("missing delegation reached admission: %d %+v", status, body)
	}
}

func TestMatchesOnlyOneSegmentDeleteRoute(t *testing.T) {
	for path, want := range map[string]bool{
		"/internal/trading-review/v1/source-artifacts/201":     true,
		"/internal/trading-review/v1/source-artifacts/":        false,
		"/internal/trading-review/v1/source-artifacts/201/raw": false,
		"/internal/trading-review/v1/source-artifacts":         false,
		"/internal/trading-review/v1/books/201":                false,
	} {
		if got := rawdelete.Matches(httptest.NewRequest(http.MethodDelete, path, nil)); got != want {
			t.Fatalf("%s matched %t", path, got)
		}
	}
	if rawdelete.Matches(httptest.NewRequest(http.MethodGet, "/internal/trading-review/v1/source-artifacts/201", nil)) {
		t.Fatal("a GET matched the DELETE route")
	}
	if _, err := rawdelete.New(nil, time.Second); err == nil {
		t.Fatal("a handler without admission was prepared")
	}
}
