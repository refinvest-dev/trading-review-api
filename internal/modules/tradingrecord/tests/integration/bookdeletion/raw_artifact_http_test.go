package bookdeletion_test

import (
	"context"
	_ "embed"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

//go:embed testdata/raw-artifact-delete-authority-candidate.sql
var rawDeleteAuthorityFixture string

const (
	rawDeletePath     = "/internal/trading-review/v1/source-artifacts/"
	rawDeleteScope    = "trading-review:import:artifact:delete"
	rawDeleteAudience = "refinvest:trading-review:import:v1"
)

func setupRawDeletionHTTP(t *testing.T) fixture {
	t.Helper()
	f := setupRawAdmission(t)
	f.exec(t, rawDeleteAuthorityFixture)

	return f
}

func newRawDeletionAuthority(t *testing.T) *deletionAuthority {
	t.Helper()
	return newDeletionAuthorityIn(t, rawDeleteScope, rawDeleteAudience)
}

func (f fixture) serveRawDeletionHTTP(t *testing.T, authority *deletionAuthority, nextID func(context.Context) (int64, error)) *httptest.Server {
	t.Helper()
	handler, close, err := bootstrap.NewRawArtifactDeletionHTTP(f.db.Pool, f.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)

	return server
}

func callRawDeleteHTTP(t *testing.T, server *httptest.Server, credentials owneradmission.Request,
	target, key string, body io.Reader, change func(*http.Request), status int) map[string]any {
	t.Helper()
	return callSubtreeDeleteHTTP(t, server, credentials, rawDeletePath, target, key, body, change, status)
}

func TestRawArtifactDeletionHTTPProjectsRequestAndRevalidatesReplay(t *testing.T) {
	f := setupRawDeletionHTTP(t)
	authority := newRawDeletionAuthority(t)
	var allocations atomic.Int32
	server := f.serveRawDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		allocations.Add(1)
		return rawRequestID, nil
	})
	credentials := authority.request(t, rawDeleteScope)
	target := strconv.FormatInt(rawDelete.ArtifactID, 10)

	accepted := callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, nil, nil, 202)
	counts, _ := accepted["affectedResources"].(map[string]any)
	wantCounts := map[string]any{
		"accounts": float64(0), "books": float64(0), "importSessions": float64(0), "artifacts": float64(1),
		"ledgerRevisions": float64(0), "analysisRuns": float64(0), "reprocessingRuns": float64(0),
		"snapshotStatus": "REQUEST_TIME_SNAPSHOT",
	}
	if len(accepted) != 17 || accepted["id"] != strconv.FormatInt(rawRequestID, 10) ||
		accepted["targetType"] != "TRADING_SOURCE_ARTIFACT" || accepted["targetId"] != target ||
		accepted["requestedScope"] != "RAW_ONLY" || accepted["state"] != "REQUESTED" ||
		!reflect.DeepEqual(counts, wantCounts) || accepted["primaryPurgeStatus"] != "NOT_APPLICABLE" ||
		accepted["objectPurgeStatus"] != "NOT_STARTED" || accepted["computeRuntimePurgeStatus"] != "NOT_STARTED" ||
		accepted["backupPurgeStatus"] != "NOT_APPLICABLE" || accepted["retryable"] != true ||
		accepted["startedAt"] != nil || accepted["completedAt"] != nil || accepted["failure"] != nil {
		t.Fatalf("unexpected Raw-only DELETE response: %+v", accepted)
	}
	if _, present := accepted["backupPurgeDueAt"]; present {
		t.Fatal("Raw-only response invented a backup purge deadline")
	}
	trace, _ := authority.lastTrace.Load().(string)
	if !strings.HasPrefix(trace, "00-"+deleteTraceID+"-") || trace == deleteTraceParent {
		t.Fatal("authority did not receive a child span of the verified trace")
	}
	f.assertRawAdmitted(t, rawRequestID)

	if replay := callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, nil, nil, 202); !reflect.DeepEqual(accepted, replay) {
		t.Fatalf("same key changed the original receipt: %+v", replay)
	}
	if bound := callRawDeleteHTTP(t, server, credentials, target, "other-raw-key", nil, nil, 202); !reflect.DeepEqual(accepted, bound) {
		t.Fatalf("new key did not bind the original request: %+v", bound)
	}
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, "203", rawDelete.Key, nil, nil, 409), "IDEMPOTENCY_PAYLOAD_CONFLICT", false)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, "999", "absent-key", nil, nil, 404), "RESOURCE_NOT_FOUND", false)

	f.exec(t, `UPDATE auth_member_access SET allowed=false,revision=8 WHERE member_id=$1::text::bigint`, ownerID)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, nil, nil, 403), "MEMBER_ACCESS_DENIED", false)
	if allocations.Load() != 1 {
		t.Fatalf("replay, bound key or rejected request allocated another ID: %d", allocations.Load())
	}
}

func TestRawArtifactDeletionHTTPRejectsOtherScopesAndStrictInput(t *testing.T) {
	f := setupRawDeletionHTTP(t)
	authority := newRawDeletionAuthority(t)
	allocate := func(context.Context) (int64, error) {
		t.Error("rejected request allocated a deletion ID")
		return rawRequestID, nil
	}
	server := f.serveRawDeletionHTTP(t, authority, allocate)
	credentials := authority.request(t, rawDeleteScope)
	target := strconv.FormatInt(rawDelete.ArtifactID, 10)

	for _, scope := range []string{"trading-review:import:upload", "trading-review:import:create", deleteScope, deleteAccountScope} {
		requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, authority.request(t, scope), target, rawDelete.Key, nil, nil, 403),
			"CALLER_NOT_ALLOWED", false)
	}
	authority.options.Callers[0].DeleteArtifactAllowed = false
	forbidden := f.serveRawDeletionHTTP(t, authority, allocate)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, forbidden, credentials, target, rawDelete.Key, nil, nil, 403),
		"CALLER_NOT_ALLOWED", false)
	if authority.calls.Load() != 0 {
		t.Fatal("a rejected scope or caller reached the authority service")
	}
	authority.wrongScope.Store(true)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, nil, nil, 503),
		"AUTHORITY_UNAVAILABLE", true)
	authority.wrongScope.Store(false)

	for _, bad := range []string{"0" + target, "9223372036854775808", "%32" + target[1:], target + "?owner=202", target + "?"} {
		requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, bad, rawDelete.Key, nil, nil, 400),
			"REQUEST_INVALID", false)
	}
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, strings.NewReader("{}"), nil, 400),
		"REQUEST_INVALID", false)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, target, rawDelete.Key, nil, func(r *http.Request) {
		r.Header.Add("Idempotency-Key", rawDelete.Key)
	}, 400), "IDEMPOTENCY_KEY_INVALID", false)
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, credentials, target, "invalid key", nil, nil, 400),
		"IDEMPOTENCY_KEY_INVALID", false)
	f.assertRawNotAdmitted(t)
}

func TestRawArtifactDeletionHTTPRechecksRevisionAfterIDPreparation(t *testing.T) {
	f := setupRawDeletionHTTP(t)
	authority := newRawDeletionAuthority(t)
	server := f.serveRawDeletionHTTP(t, authority, func(ctx context.Context) (int64, error) {
		_, err := f.db.Other.Exec(ctx, "UPDATE auth_member_access SET revision=8 WHERE member_id=$1::text::bigint", ownerID)
		return rawRequestID, err
	})
	requireDeleteHTTPError(t, callRawDeleteHTTP(t, server, authority.request(t, rawDeleteScope),
		strconv.FormatInt(rawDelete.ArtifactID, 10), rawDelete.Key, nil, nil, 503), "AUTHORITY_UNAVAILABLE", true)
	f.assertRawNotAdmitted(t)
}

func TestRawArtifactDeletionHTTPRecoversCommittedRequestAfterUnknown(t *testing.T) {
	f := setupRawDeletionHTTP(t)
	authority := newRawDeletionAuthority(t)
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
		return rawRequestID, nil
	}
	broken := faulted.serveRawDeletionHTTP(t, authority, nextID)
	credentials := authority.request(t, rawDeleteScope)
	target := strconv.FormatInt(rawDelete.ArtifactID, 10)

	unknown := callRawDeleteHTTP(t, broken, credentials, target, rawDelete.Key, nil, nil, 503)
	requireDeleteHTTPError(t, unknown, "DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN", true)
	if unknown["message"] != "원본 삭제 접수 결과를 확인할 수 없습니다. 같은 키와 원본으로 다시 시도해 주세요." ||
		fault.Load() == nil || fault.Load().Tag() != "COMMIT" {
		t.Fatal("Raw-only DELETE did not expose the expected committed-but-unknown outcome")
	}

	healthy := f.serveRawDeletionHTTP(t, authority, nextID)
	replay := callRawDeleteHTTP(t, healthy, credentials, target, rawDelete.Key, nil, nil, 202)
	if replay["id"] != strconv.FormatInt(rawRequestID, 10) || replay["state"] != "REQUESTED" || allocations.Load() != 1 {
		t.Fatalf("original Raw-only request was not recovered: %+v", replay)
	}
	f.assertRawAdmitted(t, rawRequestID)
}
