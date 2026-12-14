package bookdeletion_test

import (
	"context"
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

const deleteAccountPath = "/internal/trading-review/v1/accounts/"

func TestAccountDeletionHTTPProjectsRequestAndRevalidatesReplay(t *testing.T) {
	f := setupAccountDeletionHTTP(t)
	authority := newDeletionAuthorityFor(t, deleteAccountScope)
	var allocations atomic.Int32
	server := f.serveAccountDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		allocations.Add(1)
		return accountRequestID, nil
	})
	credentials := authority.request(t, deleteAccountScope)
	target := strconv.FormatInt(freshAccountDelete.AccountID, 10)
	key := freshAccountDelete.Key

	accepted := callAccountDeleteHTTP(t, server, credentials, target, key, nil, nil, 202)
	counts, _ := accepted["affectedResources"].(map[string]any)
	if len(accepted) != 18 || accepted["targetType"] != "TRADING_ACCOUNT" || accepted["targetId"] != target ||
		accepted["id"] != strconv.FormatInt(accountRequestID, 10) || accepted["requestedScope"] != "ACCOUNT_SUBTREE" ||
		accepted["state"] != "REQUESTED" || counts["accounts"] != float64(1) || counts["books"] != float64(1) ||
		counts["snapshotStatus"] != "REQUEST_TIME_SNAPSHOT" || accepted["failure"] != nil {
		t.Fatalf("unexpected Account DELETE response: %+v", accepted)
	}
	trace, _ := authority.lastTrace.Load().(string)
	if !strings.HasPrefix(trace, "00-"+deleteTraceID+"-") || trace == deleteTraceParent {
		t.Fatal("authority did not receive a child span of the verified trace")
	}
	if replay := callAccountDeleteHTTP(t, server, credentials, target, key, nil, nil, 202); !reflect.DeepEqual(accepted, replay) {
		t.Fatalf("same key changed the original receipt: %+v", replay)
	}
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, "202", key, nil, nil, 409), "IDEMPOTENCY_PAYLOAD_CONFLICT", false)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, target, "another-key", nil, nil, 410), "RESOURCE_DELETED", false)
	foreign := callAccountDeleteHTTP(t, server, credentials, "202", "another-key", nil, nil, 404)
	absent := callAccountDeleteHTTP(t, server, credentials, "777", "another-key", nil, nil, 404)
	requireDeleteHTTPError(t, foreign, "RESOURCE_NOT_FOUND", false)
	if !reflect.DeepEqual(foreign, absent) {
		t.Fatal("foreign Account was distinguishable from missing Account")
	}

	f.exec(t, `UPDATE auth_member_access SET allowed=false,revision=8 WHERE member_id=$1::text::bigint`, ownerID)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, target, key, nil, nil, 403), "MEMBER_ACCESS_DENIED", false)
	if allocations.Load() != 1 {
		t.Fatalf("replay or rejected request allocated another ID: %d", allocations.Load())
	}
}

func TestAccountDeletionHTTPRejectsWrongProfileAndStrictInput(t *testing.T) {
	f := setupAccountDeletionHTTP(t)
	authority := newDeletionAuthorityFor(t, deleteAccountScope)
	allocate := func(context.Context) (int64, error) {
		t.Error("rejected request allocated a deletion ID")
		return accountRequestID, nil
	}
	server := f.serveAccountDeletionHTTP(t, authority, allocate)
	credentials := authority.request(t, deleteAccountScope)
	target := strconv.FormatInt(freshAccountDelete.AccountID, 10)
	key := freshAccountDelete.Key

	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, authority.request(t, deleteScope), target, key, nil, nil, 403),
		"CALLER_NOT_ALLOWED", false)
	authority.options.Callers[0].DeleteAccountAllowed = false
	forbidden := f.serveAccountDeletionHTTP(t, authority, allocate)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, forbidden, credentials, target, key, nil, nil, 403),
		"CALLER_NOT_ALLOWED", false)
	if authority.calls.Load() != 0 {
		t.Fatal("a rejected scope or caller reached the authority service")
	}
	authority.wrongScope.Store(true)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, target, key, nil, nil, 503),
		"AUTHORITY_UNAVAILABLE", true)
	authority.wrongScope.Store(false)

	for _, bad := range []string{"0" + target, "9223372036854775808", "%39" + target[1:], target + "?owner=202"} {
		requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, bad, key, nil, nil, 400),
			"REQUEST_INVALID", false)
	}
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, target, key, strings.NewReader("{}"), nil, 400),
		"REQUEST_INVALID", false)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, credentials, target, key, nil, func(r *http.Request) {
		r.Header.Add("Idempotency-Key", key)
	}, 400), "IDEMPOTENCY_KEY_INVALID", false)
	requireNoAccountHTTPAdmission(t, f)
}

func TestAccountDeletionHTTPRechecksRevisionAfterIDPreparation(t *testing.T) {
	f := setupAccountDeletionHTTP(t)
	authority := newDeletionAuthorityFor(t, deleteAccountScope)
	server := f.serveAccountDeletionHTTP(t, authority, func(ctx context.Context) (int64, error) {
		_, err := f.db.Other.Exec(ctx, "UPDATE auth_member_access SET revision=8 WHERE member_id=$1::text::bigint", ownerID)
		return accountRequestID, err
	})
	target := strconv.FormatInt(freshAccountDelete.AccountID, 10)
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, server, authority.request(t, deleteAccountScope),
		target, freshAccountDelete.Key, nil, nil, 503), "AUTHORITY_UNAVAILABLE", true)
	requireNoAccountHTTPAdmission(t, f)
}

func TestAccountDeletionHTTPReplaysLegacyReceiptWithoutLiveAccount(t *testing.T) {
	f := setupAccountDeletionHTTP(t)
	f.seedLegacyAccountReceipt(t)
	authority := newDeletionAuthorityFor(t, deleteAccountScope)
	server := f.serveAccountDeletionHTTP(t, authority, func(context.Context) (int64, error) {
		t.Error("legacy replay allocated a new deletion ID")
		return 0, nil
	})
	replay := callAccountDeleteHTTP(t, server, authority.request(t, deleteAccountScope),
		"777", "legacy-account", nil, nil, 202)
	counts, _ := replay["affectedResources"].(map[string]any)
	if replay["id"] != "61" || replay["targetId"] != "777" || replay["state"] != "PURGING_OBJECTS" ||
		counts["snapshotStatus"] != "LEGACY_PARTIAL" || counts["importSessions"] != float64(9) ||
		replay["primaryPurgeStatus"] != "IN_PROGRESS" || replay["computeRuntimePurgeStatus"] != "IN_PROGRESS" {
		t.Fatalf("legacy Account replay lost its receipt or fabricated evidence: %+v", replay)
	}
}

func TestAccountDeletionHTTPRecoversCommittedRequestAfterUnknown(t *testing.T) {
	f := setupAccountDeletionHTTP(t)
	authority := newDeletionAuthorityFor(t, deleteAccountScope)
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
		return accountRequestID, nil
	}
	broken := faulted.serveAccountDeletionHTTP(t, authority, nextID)
	credentials := authority.request(t, deleteAccountScope)
	target := strconv.FormatInt(freshAccountDelete.AccountID, 10)
	key := freshAccountDelete.Key
	requireDeleteHTTPError(t, callAccountDeleteHTTP(t, broken, credentials, target, key, nil, nil, 503),
		"DELETE_ACCOUNT_OUTCOME_UNKNOWN", true)
	if triggered := fault.Load(); triggered == nil || triggered.Tag() != "COMMIT" {
		t.Fatal("the Account write COMMIT response was not interrupted")
	}

	healthy := f.serveAccountDeletionHTTP(t, authority, nextID)
	replay := callAccountDeleteHTTP(t, healthy, credentials, target, key, nil, nil, 202)
	if replay["id"] != strconv.FormatInt(accountRequestID, 10) || replay["state"] != "REQUESTED" || allocations.Load() != 1 {
		t.Fatalf("original Account request was not recovered: %+v", replay)
	}
}

func setupAccountDeletionHTTP(t *testing.T) fixture {
	t.Helper()
	f := setupRunMembershipGuard(t)
	f.installAccountAdmission(t)
	f.exec(t, accountDeleteAuthorityFixture)
	return f
}

func (f fixture) serveAccountDeletionHTTP(t *testing.T, authority *deletionAuthority, nextID func(context.Context) (int64, error)) *httptest.Server {
	t.Helper()
	handler, close, err := bootstrap.NewAccountDeletionHTTP(f.db.Pool, f.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(close)
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	return server
}

func callAccountDeleteHTTP(t *testing.T, server *httptest.Server, credentials owneradmission.Request,
	target, key string, body io.Reader, change func(*http.Request), status int) map[string]any {
	t.Helper()
	return callSubtreeDeleteHTTP(t, server, credentials, deleteAccountPath, target, key, body, change, status)
}

func requireNoAccountHTTPAdmission(t *testing.T, f fixture) {
	t.Helper()
	f.expectAccountState(t, `
SELECT NOT EXISTS (SELECT 1 FROM trading_deletion_requests WHERE id=$1 OR target_type='TRADING_ACCOUNT')
AND EXISTS (SELECT 1 FROM trading_accounts WHERE id=$2 AND status='ACTIVE' AND deletion_generation=0)`)
}

const accountDeleteAuthorityFixture = `
ALTER TABLE auth_authority_callers ADD COLUMN account_delete_allowed boolean NOT NULL DEFAULT false;
UPDATE auth_authority_callers SET account_delete_allowed=true WHERE caller_id='core-api';

CREATE FUNCTION lock_trading_account_delete_member(target_member_id bigint, approved_revision bigint)
RETURNS boolean
LANGUAGE SQL VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
RETURN (
    WITH policy AS MATERIALIZED (
        SELECT p.singleton FROM auth_authority_policy p
        WHERE p.singleton=1 AND p.schema_version=1 AND p.ready AND NOT pg_is_in_recovery()
        FOR SHARE OF p
    ), callers AS MATERIALIZED (
        SELECT c.caller_id,c.enabled,c.ingress,c.authority,c.account_delete_allowed
        FROM auth_authority_callers c CROSS JOIN policy
        WHERE c.caller_id IN ('core-api','trading-review-api')
        ORDER BY c.caller_id FOR SHARE OF c
    )
    SELECT CASE
        WHEN NOT a.allowed OR NOT c.enabled OR NOT c.ingress OR NOT c.account_delete_allowed
          OR NOT q.enabled OR NOT q.authority THEN false
        WHEN a.revision=approved_revision THEN true
        ELSE NULL
    END
    FROM auth_member_access a
    JOIN callers c ON c.caller_id='core-api'
    JOIN callers q ON q.caller_id='trading-review-api'
    WHERE a.member_id=target_member_id AND target_member_id>0 AND approved_revision>0
    FOR SHARE OF a
);
REVOKE ALL ON FUNCTION lock_trading_account_delete_member(bigint,bigint) FROM PUBLIC;`
