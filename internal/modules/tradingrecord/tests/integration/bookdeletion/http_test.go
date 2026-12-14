package bookdeletion_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const deleteBookPath = "/internal/trading-review/v1/books/"
const deleteTraceID = "12345678901234567890123456789012"
const deleteTraceParent = "00-" + deleteTraceID + "-1234567890123456-01"

func (f fixture) serveDeletionHTTP(t *testing.T, authority *deletionAuthority, nextID func(context.Context) (int64, error)) *httptest.Server {
	t.Helper()

	handler, close, err := bootstrap.NewBookDeletionHTTP(f.db.Pool, f.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	return server
}

func callDeleteHTTP(t *testing.T, server *httptest.Server, credentials owneradmission.Request,
	target, key string, body io.Reader, change func(*http.Request), status int) map[string]any {
	t.Helper()
	return callSubtreeDeleteHTTP(t, server, credentials, deleteBookPath, target, key, body, change, status)
}

func callSubtreeDeleteHTTP(t *testing.T, server *httptest.Server, credentials owneradmission.Request,
	prefix, target, key string, body io.Reader, change func(*http.Request), status int) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, server.URL+prefix+target, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+credentials.ServiceCredential)
	req.Header.Set("X-RefInvest-User-Delegation", credentials.Delegation)
	req.Header.Set("Idempotency-Key", key)
	req.Header.Set("Traceparent", deleteTraceParent)
	req.Header.Set("Baggage", "private=fixture")
	if change != nil {
		change(req)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var fields map[string]any
	if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("Content-Type") != "application/json" || json.NewDecoder(res.Body).Decode(&fields) != nil {
		t.Fatalf("expected JSON status %d and no-store, got %d", status, res.StatusCode)
	}
	return fields
}

func requireDeleteHTTPError(t *testing.T, fields map[string]any, code string, retryable bool) {
	t.Helper()
	message, ok := fields["message"].(string)
	if len(fields) != 4 || fields["code"] != code || fields["traceId"] != deleteTraceID ||
		fields["retryable"] != retryable || !ok || message == "" {
		t.Fatalf("invalid subtree DELETE error: %+v", fields)
	}
}

func TestBookDeletionHTTPProjectsAcceptedAndCurrentReplay(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	var allocations atomic.Int32
	server := f.serveDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		allocations.Add(1)
		return requestID, nil
	})
	credentials := authority.request(t, deleteScope)
	key := freshBookDelete.Key

	accepted := callDeleteHTTP(t, server, credentials, bookID, key, nil, nil, 202)
	counts, _ := accepted["affectedResources"].(map[string]any)
	wantCounts := map[string]any{
		"accounts": float64(0), "books": float64(1), "importSessions": float64(1), "artifacts": float64(1),
		"ledgerRevisions": float64(1), "analysisRuns": float64(0), "reprocessingRuns": float64(0),
		"snapshotStatus": "REQUEST_TIME_SNAPSHOT",
	}
	if len(accepted) != 18 || accepted["id"] != "9223372036854775805" || accepted["targetType"] != "TRADING_BOOK" ||
		accepted["targetId"] != bookID || accepted["requestedScope"] != "BOOK_SUBTREE" || accepted["state"] != "REQUESTED" ||
		!reflect.DeepEqual(counts, wantCounts) || accepted["primaryPurgeStatus"] != "NOT_STARTED" ||
		accepted["objectPurgeStatus"] != "NOT_STARTED" || accepted["computeRuntimePurgeStatus"] != "NOT_STARTED" ||
		accepted["backupPurgeStatus"] != "IN_PROGRESS" || accepted["failure"] != nil || accepted["retryable"] != true ||
		accepted["startedAt"] != nil || accepted["completedAt"] != nil {
		t.Fatalf("unexpected Book DELETE response: %+v", accepted)
	}
	for _, field := range []string{"revokedAt", "requestedAt", "updatedAt", "backupPurgeDueAt"} {
		value, _ := accepted[field].(string)
		if _, err := time.Parse(time.RFC3339Nano, value); err != nil || !strings.HasSuffix(value, "Z") {
			t.Fatalf("invalid Book DELETE timestamp %s: %v", field, accepted[field])
		}
	}
	trace, _ := authority.lastTrace.Load().(string)
	if !strings.HasPrefix(trace, "00-"+deleteTraceID+"-") || trace == deleteTraceParent {
		t.Fatal("authority did not receive a child span of the validated trace")
	}

	replay := callDeleteHTTP(t, server, credentials, bookID, key, nil, nil, 202)
	if !reflect.DeepEqual(accepted, replay) || allocations.Load() != 1 {
		t.Fatalf("same key changed the initial receipt: %+v", replay)
	}
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, "302", key, nil, nil, 409), "IDEMPOTENCY_PAYLOAD_CONFLICT", false)
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, "other-key", nil, nil, 410), "RESOURCE_DELETED", false)
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, "302", "other-key", nil, nil, 404), "RESOURCE_NOT_FOUND", false)

	f.exec(t, `UPDATE trading_deletion_requests SET state='FAILED', updated_at=now(), failure_code='DELETION_PARTIALLY_COMPLETED';
INSERT INTO trading_deletion_checkpoints (request_id,component,verified_at)
SELECT r.id, c.component, r.updated_at FROM trading_deletion_requests r
CROSS JOIN (VALUES ('PRIMARY_DATA'), ('DERIVED_RESULTS'), ('COMPUTE_RUNTIME')) c(component)`)
	replay = callDeleteHTTP(t, server, credentials, bookID, key, nil, nil, 202)
	failure, _ := replay["failure"].(map[string]any)
	if replay["id"] != accepted["id"] || replay["state"] != "FAILED" || replay["retryable"] != false ||
		replay["primaryPurgeStatus"] != "COMPLETED" || replay["objectPurgeStatus"] != "FAILED" ||
		replay["computeRuntimePurgeStatus"] != "COMPLETED" || failure["code"] != "DELETION_PARTIALLY_COMPLETED" ||
		failure["retryable"] != false || allocations.Load() != 1 {
		t.Fatalf("replay lost the current failure projection: %+v", replay)
	}
}

func TestBookDeletionHTTPReplaysCompletedLegacyRequestWithoutRoot(t *testing.T) {
	f := setupWorkflow(t)
	f.seedLegacyReceipt(t)
	f.exec(t, `
UPDATE auth_authority_callers SET book_delete_allowed=true WHERE caller_id='core-api';
INSERT INTO trading_deletion_checkpoints
SELECT r.id, c.component, r.requested_at FROM trading_deletion_requests r
CROSS JOIN (VALUES ('DERIVED_RESULTS'), ('RAW_OBJECTS'), ('RAW_KEYS'), ('TEMPORARY_COPIES'), ('COMPUTE_RUNTIME')) c(component);
UPDATE trading_deletion_requests SET state='COMPLETED', completed_at=now(), updated_at=now();
DELETE FROM trading_books WHERE id=9223372036854775807;
DELETE FROM trading_accounts WHERE id=9223372036854775806;`)
	authority := newDeletionAuthority(t)
	server := f.serveDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		t.Error("legacy replay reached ID allocation")
		return 0, nil
	})

	replay := callDeleteHTTP(t, server, authority.request(t, deleteScope), bookID, "legacy", nil, nil, 202)
	counts, _ := replay["affectedResources"].(map[string]any)
	if replay["id"] != "9223372036854775805" || replay["state"] != "COMPLETED" ||
		replay["primaryPurgeStatus"] != "COMPLETED" || replay["objectPurgeStatus"] != "COMPLETED" ||
		replay["computeRuntimePurgeStatus"] != "COMPLETED" || replay["backupPurgeStatus"] != "IN_PROGRESS" ||
		replay["completedAt"] == nil || replay["retryable"] != false ||
		counts["snapshotStatus"] != "LEGACY_PARTIAL" || counts["artifacts"] != float64(4) {
		t.Fatalf("legacy replay lost retained state: %+v", replay)
	}
}

func TestBookDeletionHTTPRejectsInvalidWireBeforeStorage(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	server := f.serveDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		t.Error("invalid request reached ID allocation")
		return requestID, nil
	})
	credentials := authority.request(t, deleteScope)
	key := freshBookDelete.Key
	for _, target := range []string{"0" + bookID, "9223372036854775808", "%39" + bookID[1:], bookID + "?", bookID + "?a=1"} {
		requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, target, key, nil, nil, 400), "REQUEST_INVALID", false)
	}
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, key, strings.NewReader("{}"), nil, 400), "REQUEST_INVALID", false)
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, key, strings.NewReader("{}"), func(r *http.Request) {
		r.ContentLength = -1 // Send chunked framing with no trusted Content-Length.
	}, 400), "REQUEST_INVALID", false)
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, key, nil, func(r *http.Request) {
		r.Header.Add("Idempotency-Key", key)
	}, 400), "IDEMPOTENCY_KEY_INVALID", false)
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, "invalid key", nil, nil, 400), "IDEMPOTENCY_KEY_INVALID", false)

	calls := authority.calls.Load()
	wrongScope := authority.request(t, "trading-review:owner:books:create")
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, wrongScope, bookID, key, nil, nil, 403), "CALLER_NOT_ALLOWED", false)
	credentials.Delegation = "invalid"
	requireDeleteHTTPError(t, callDeleteHTTP(t, server, credentials, bookID, key, nil, nil, 401), "USER_DELEGATION_INVALID", false)
	if authority.calls.Load() != calls {
		t.Fatal("invalid delegation reached the authority service")
	}
	f.assertNoAdmission(t)
}

func TestBookDeletionHTTPRecoversCommittedRequestAfterUnknown(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	var allocations atomic.Int32
	var wire *postgres.CommitWire
	var fault atomic.Pointer[postgres.CommitFaultConn]
	cfg := f.db.Pool.Config()
	cfg.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && allocations.Load() == 1 && fault.Load() == nil {
			fault.Store(wire.Arm(postgres.CommitResponseHidden, nil))
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, cfg)
	db := f.db
	db.Pool = wire.Pool
	faulted := bindFixture(t, f.context, db)
	nextID := func(context.Context) (int64, error) {
		allocations.Add(1)
		return requestID, nil
	}
	broken := faulted.serveDeletionHTTP(t, authority, nextID)
	credentials := authority.request(t, deleteScope)
	key := freshBookDelete.Key
	unknown := callDeleteHTTP(t, broken, credentials, bookID, key, nil, nil, 503)
	requireDeleteHTTPError(t, unknown, "DELETE_BOOK_OUTCOME_UNKNOWN", true)
	if unknown["message"] != "Book 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 Book으로 다시 시도해 주세요." ||
		fault.Load() == nil || fault.Load().Tag() != "COMMIT" {
		t.Fatal("Book DELETE did not expose the expected committed-but-unknown outcome")
	}

	healthy := f.serveDeletionHTTP(t, authority, nextID)
	replay := callDeleteHTTP(t, healthy, credentials, bookID, key, nil, nil, 202)
	if replay["id"] != "9223372036854775805" || replay["state"] != "REQUESTED" || allocations.Load() != 1 {
		t.Fatalf("Book DELETE retry did not recover the committed receipt: %+v", replay)
	}
}
