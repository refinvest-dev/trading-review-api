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

//go:embed testdata/session-delete-authority-candidate.sql
var sessionDeleteAuthorityFixture string

const (
	sessionDeletePath     = "/internal/trading-review/v1/import-sessions/"
	sessionDeleteScope    = "trading-review:import:session:delete"
	sessionDeleteAudience = "refinvest:trading-review:import:v1"
)

func setupSessionDeletionHTTP(t *testing.T) (fixture, *deletionAuthority) {
	t.Helper()
	f := setupSessionAdmission(t)
	f.exec(t, sessionDeleteAuthorityFixture)

	return f, newDeletionAuthorityIn(t, sessionDeleteScope, sessionDeleteAudience)
}

func (f fixture) serveSessionDeletionHTTP(t *testing.T, authority *deletionAuthority, nextID func(context.Context) (int64, error)) *httptest.Server {
	t.Helper()
	handler, close, err := bootstrap.NewSessionDeletionHTTP(f.db.Pool, f.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)

	return server
}

func callSessionDeleteHTTP(t *testing.T, server *httptest.Server, credentials owneradmission.Request,
	target, key string, body io.Reader, change func(*http.Request), status int) map[string]any {
	t.Helper()
	return callSubtreeDeleteHTTP(t, server, credentials, sessionDeletePath, target, key, body, change, status)
}

func TestSessionDeletionHTTPProjectsRequestAndRevalidatesReplay(t *testing.T) {
	f, authority := setupSessionDeletionHTTP(t)
	var allocations atomic.Int32
	server := f.serveSessionDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		allocations.Add(1)
		return admittedSessionID, nil
	})
	credentials := authority.request(t, sessionDeleteScope)
	target := strconv.FormatInt(sessionDelete.SessionID, 10)

	accepted := callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, nil, 202)
	counts, _ := accepted["affectedResources"].(map[string]any)
	wantCounts := map[string]any{
		"accounts": float64(0), "books": float64(0), "importSessions": float64(1), "artifacts": float64(2),
		"ledgerRevisions": float64(1), "analysisRuns": float64(0), "reprocessingRuns": float64(0),
		"snapshotStatus": "REQUEST_TIME_SNAPSHOT",
	}
	if len(accepted) != 18 || accepted["id"] != strconv.FormatInt(admittedSessionID, 10) ||
		accepted["targetType"] != "TRADING_IMPORT_SESSION" || accepted["targetId"] != target ||
		accepted["requestedScope"] != "IMPORT_SESSION_SUBTREE" || accepted["state"] != "REQUESTED" ||
		!reflect.DeepEqual(counts, wantCounts) || accepted["primaryPurgeStatus"] != "NOT_STARTED" ||
		accepted["objectPurgeStatus"] != "NOT_STARTED" || accepted["computeRuntimePurgeStatus"] != "NOT_STARTED" ||
		accepted["backupPurgeStatus"] != "IN_PROGRESS" || accepted["backupPurgeDueAt"] == nil ||
		accepted["retryable"] != true || accepted["failure"] != nil {
		t.Fatalf("unexpected ImportSession DELETE response: %+v", accepted)
	}

	if replay := callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, nil, 202); !reflect.DeepEqual(accepted, replay) {
		t.Fatalf("same key changed the original receipt: %+v", replay)
	}
	if bound := callSessionDeleteHTTP(t, server, credentials, target, "other-session-key", nil, nil, 202); !reflect.DeepEqual(accepted, bound) {
		t.Fatalf("new key did not bind the original request: %+v", bound)
	}
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, "102", sessionDelete.Key, nil, nil, 409), "IDEMPOTENCY_PAYLOAD_CONFLICT", false)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, "999", "absent-key", nil, nil, 404), "RESOURCE_NOT_FOUND", false)

	// The Core lock reads the caller grant in the admission Tx, so a later revocation also stops a replay.
	f.exec(t, `UPDATE auth_authority_callers SET import_session_delete_allowed=false WHERE caller_id='core-api'`)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, nil, 403), "MEMBER_ACCESS_DENIED", false)
	f.exec(t, `UPDATE auth_authority_callers SET import_session_delete_allowed=true WHERE caller_id='core-api'`)
	f.exec(t, `UPDATE auth_member_access SET allowed=false,revision=8 WHERE member_id=$1::text::bigint`, ownerID)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, nil, 403), "MEMBER_ACCESS_DENIED", false)
	if allocations.Load() != 1 {
		t.Fatalf("replay, bound key or rejected request allocated another ID: %d", allocations.Load())
	}
}

func TestSessionDeletionHTTPRejectsOtherScopesAndStrictInput(t *testing.T) {
	f, authority := setupSessionDeletionHTTP(t)
	allocate := func(context.Context) (int64, error) {
		t.Error("rejected request allocated a deletion ID")
		return admittedSessionID, nil
	}
	server := f.serveSessionDeletionHTTP(t, authority, allocate)
	credentials := authority.request(t, sessionDeleteScope)
	target := strconv.FormatInt(sessionDelete.SessionID, 10)

	for _, scope := range []string{rawDeleteScope, deleteScope, deleteAccountScope, "trading-review:import:session:read"} {
		requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, authority.request(t, scope), target, sessionDelete.Key, nil, nil, 403),
			"CALLER_NOT_ALLOWED", false)
	}
	authority.options.Callers[0].DeleteImportSessionAllowed = false
	forbidden := f.serveSessionDeletionHTTP(t, authority, allocate)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, forbidden, credentials, target, sessionDelete.Key, nil, nil, 403),
		"CALLER_NOT_ALLOWED", false)
	if authority.calls.Load() != 0 {
		t.Fatal("a rejected scope or caller reached the authority service")
	}
	authority.wrongScope.Store(true)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, nil, 503),
		"AUTHORITY_UNAVAILABLE", true)
	authority.wrongScope.Store(false)

	for _, bad := range []string{"0" + target, "9223372036854775808", "%31" + target[1:], target + "?owner=202", target + "?"} {
		requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, bad, sessionDelete.Key, nil, nil, 400),
			"REQUEST_INVALID", false)
	}
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, strings.NewReader("{}"), nil, 400),
		"REQUEST_INVALID", false)
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, credentials, target, sessionDelete.Key, nil, func(r *http.Request) {
		r.Header.Add("Idempotency-Key", sessionDelete.Key)
	}, 400), "IDEMPOTENCY_KEY_INVALID", false)
	f.assertNoSessionAdmission(t)
}

func TestSessionDeletionHTTPRechecksRevisionAfterIDPreparation(t *testing.T) {
	f, authority := setupSessionDeletionHTTP(t)
	server := f.serveSessionDeletionHTTP(t, authority, func(ctx context.Context) (int64, error) {
		_, err := f.db.Other.Exec(ctx, "UPDATE auth_member_access SET revision=8 WHERE member_id=$1::text::bigint", ownerID)
		return admittedSessionID, err
	})
	requireDeleteHTTPError(t, callSessionDeleteHTTP(t, server, authority.request(t, sessionDeleteScope),
		strconv.FormatInt(sessionDelete.SessionID, 10), sessionDelete.Key, nil, nil, 503), "AUTHORITY_UNAVAILABLE", true)
	f.assertNoSessionAdmission(t)
}

func TestSessionDeletionHTTPReportsOnlyAnUnsettledCommitAsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mode      int32
		committed bool
	}{
		{name: "committed response hidden", mode: postgres.CommitResponseHidden, committed: true},
		{name: "commit not sent", mode: postgres.CommitNotSent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, authority := setupSessionDeletionHTTP(t)
			var allocations atomic.Int32
			var wire *postgres.CommitWire
			var fault atomic.Pointer[postgres.CommitFaultConn]
			cfg := f.db.Pool.Config()
			cfg.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
				if data.SQL == "commit" && allocations.Load() == 1 && fault.Load() == nil {
					fault.Store(wire.Arm(tc.mode, nil))
				}
			})
			wire = postgres.OpenCommitWire(t, f.context, cfg)
			db := f.db
			db.Pool = wire.Pool
			faulted := bindFixture(t, f.context, db)
			nextID := func(context.Context) (int64, error) {
				allocations.Add(1)
				return admittedSessionID, nil
			}
			broken := faulted.serveSessionDeletionHTTP(t, authority, nextID)
			credentials := authority.request(t, sessionDeleteScope)
			target := strconv.FormatInt(sessionDelete.SessionID, 10)

			if tc.committed {
				accepted := callSessionDeleteHTTP(t, broken, credentials, target, sessionDelete.Key, nil, nil, 202)
				if accepted["id"] != strconv.FormatInt(admittedSessionID, 10) || allocations.Load() != 1 {
					t.Fatalf("committed admission was not settled: %+v", accepted)
				}
			} else {
				unknown := callSessionDeleteHTTP(t, broken, credentials, target, sessionDelete.Key, nil, nil, 503)
				requireDeleteHTTPError(t, unknown, "DELETE_IMPORT_SESSION_OUTCOME_UNKNOWN", true)
				f.assertNoSessionAdmission(t)
			}
			if fault.Load() == nil || !fault.Load().Triggered() {
				t.Fatal("requested COMMIT transport failure was not exercised")
			}
		})
	}
}
