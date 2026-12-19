package bookdeletion_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	"github.com/refinvest-dev/trading-review-api/internal/testsupport/postgres"
)

const (
	deleteAudience          = "refinvest:trading-review:account-book:v1"
	deleteScope             = "trading-review:owner:books:delete"
	deleteAccountScope      = "trading-review:owner:accounts:delete"
	deleteIssuer            = "https://issuer.invalid/book-delete"
	deleteServiceCredential = "abcdefghijklmnopqrstuv0123456789ABCDEFGHIJK"
	deleteAuthorityKey      = "bcdefghijklmnopqrstuvw0123456789ABCDEFGHIJK"
)

type deletionAuthority struct {
	calls      atomic.Int32
	wrongScope atomic.Bool
	lastTrace  atomic.Value
	options    tradingrecord.OwnerQueryAdmissionOptions
	signer     *rsa.PrivateKey
	now        time.Time
	audience   string
}

func newDeletionAuthority(t *testing.T) *deletionAuthority {
	t.Helper()
	return newDeletionAuthorityFor(t, deleteScope)
}

func newDeletionAuthorityFor(t *testing.T, expectedScope string) *deletionAuthority {
	t.Helper()
	return newDeletionAuthorityIn(t, expectedScope, deleteAudience)
}

// newDeletionAuthorityIn serves one delegation profile: its audience and exact scope.
func newDeletionAuthorityIn(t *testing.T, expectedScope, audience string) *deletionAuthority {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	identity := &deletionAuthority{signer: key, now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), audience: audience}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity.calls.Add(1)
		identity.lastTrace.Store(r.Header.Get("Traceparent"))
		var req struct{ Delegation, ExpectedActor, CheckID string }
		if r.Method != http.MethodPost || r.URL.Path != "/internal/trading-review/v1/delegations/check" ||
			r.Header.Get("Authorization") != "Bearer "+deleteAuthorityKey || r.Header.Get("Baggage") != "" ||
			json.NewDecoder(r.Body).Decode(&req) != nil || req.ExpectedActor != "core-api" || req.CheckID == "" {
			t.Error("invalid deletion authority request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		token, _, err := jwt.NewParser().ParseUnverified(req.Delegation, jwt.MapClaims{})
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		claims := token.Claims.(jwt.MapClaims)
		if claims["scope"] != expectedScope || claims["aud"] != audience {
			t.Error("wrong operation reached deletion authority")
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		digest := sha256.Sum256([]byte(req.Delegation))
		reply := map[string]any{
			"active": true, "checkId": req.CheckID, "tokenSha256": hex.EncodeToString(digest[:]),
			"checkedAt": identity.now.Format(time.RFC3339Nano), "actor": req.ExpectedActor, "policyRevision": "7",
		}
		for _, field := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
			reply[field] = claims[field]
		}
		if identity.wrongScope.Load() {
			reply["scope"] = "trading-review:owner:books:create"
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error("writing deletion authority reply failed")
		}
	}))
	t.Cleanup(server.Close)

	trust := x509.NewCertPool()
	trust.AddCert(server.Certificate())
	identity.options = tradingrecord.OwnerQueryAdmissionOptions{
		Keys: []tradingrecord.OwnerQueryVerificationKey{{Issuer: deleteIssuer, KID: "book-delete", Public: &key.PublicKey}},
		Callers: []tradingrecord.OwnerQueryCaller{{
			ID: "core-api", Credentials: []string{deleteServiceCredential},
			DeleteBookAllowed: expectedScope == deleteScope, DeleteAccountAllowed: expectedScope == deleteAccountScope,
			DeleteArtifactAllowed:      expectedScope == rawDeleteScope,
			DeleteImportSessionAllowed: expectedScope == sessionDeleteScope,
		}},
		Now: func() time.Time { return identity.now }, RequestTimeout: 5 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: server.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: trust,
		AuthorityCredential: func(context.Context) (string, error) { return deleteAuthorityKey, nil },
		AuthorityTimeout:    time.Second, AuthorityConnections: 2,
	}
	return identity
}

func (a *deletionAuthority) request(t *testing.T, scope string) owneradmission.Request {
	t.Helper()

	now := a.now.Unix()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": deleteIssuer, "sub": ownerID, "aud": a.audience, "scope": scope,
		"act": map[string]string{"sub": "core-api"}, "jti": "book-delete-fixture", "iat": now, "nbf": now, "exp": now + 30,
	})
	token.Header["kid"], token.Header["typ"] = "book-delete", "refinvest-user-delegation+jwt"
	value, err := token.SignedString(a.signer)
	if err != nil {
		t.Fatal(err)
	}

	return owneradmission.Request{ServiceCredential: deleteServiceCredential, Delegation: value}
}

func deletionInput() (bookdelete.Input, error) {
	return bookdelete.Input{BookID: bookID, Key: freshBookDelete.Key}, nil
}

func TestBookDeletionIngressChecksProfileAndCurrentAuthorityOnReplay(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	allocations := 0
	admit, close, err := bootstrap.NewBookDeletionIngress(f.db.Pool, f.runner, authority.options,
		func(context.Context) (int64, error) {
			allocations++
			return requestID, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	defer close()

	wrongToken := authority.request(t, "trading-review:owner:books:create")
	_, err = admit(f.context, wrongToken, deletionInput)
	if !errors.Is(err, owneradmission.ErrForbidden) || authority.calls.Load() != 0 || allocations != 0 {
		t.Fatalf("Book creation scope reached the deletion workflow: %v", err)
	}

	request := authority.request(t, deleteScope)
	authority.wrongScope.Store(true)
	_, err = admit(f.context, request, func() (bookdelete.Input, error) {
		t.Error("unbound authority response reached the request decoder")
		return deletionInput()
	})
	if !errors.Is(err, owneradmission.ErrAuthorityUnavailable) || allocations != 0 {
		t.Fatalf("mismatched authority response was accepted: %v", err)
	}
	f.assertNoAdmission(t)
	authority.wrongScope.Store(false)

	created, err := admit(f.context, request, deletionInput)
	if err != nil || created.ID != requestID || created.Generation != 1 || allocations != 1 {
		t.Fatalf("authorized deletion did not commit: %+v, %v", created, err)
	}
	replayed, err := admit(f.context, request, deletionInput)
	if err != nil || !reflect.DeepEqual(created, replayed) || allocations != 1 {
		t.Fatalf("same key did not replay the original receipt: %+v, %v", replayed, err)
	}

	f.exec(t, `UPDATE auth_member_access SET allowed=false, revision=8 WHERE member_id=$1::text::bigint`, ownerID)
	denied, err := admit(f.context, request, deletionInput)
	if !errors.Is(err, bookdelete.ErrAuthorityDenied) || denied.ID != 0 || allocations != 1 || authority.calls.Load() != 4 {
		t.Fatalf("same key bypassed current authority or allocated again: %+v, %v", denied, err)
	}
}

func TestBookDeletionIngressRejectsUnpermittedCaller(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	authority.options.Callers[0].DeleteBookAllowed = false
	admit, close, err := bootstrap.NewBookDeletionIngress(f.db.Pool, f.runner, authority.options,
		func(context.Context) (int64, error) {
			t.Error("unauthorized caller reached allocation")
			return requestID, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	defer close()

	_, err = admit(f.context, authority.request(t, deleteScope), deletionInput)
	if !errors.Is(err, owneradmission.ErrForbidden) || authority.calls.Load() != 0 {
		t.Fatalf("valid delegation bypassed caller permission: %v", err)
	}
	f.assertNoAdmission(t)
}

func TestBookDeletionIngressRechecksAuthorityAfterIDPreparation(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	prepared := false
	admit, close, err := bootstrap.NewBookDeletionIngress(f.db.Pool, f.runner, authority.options,
		func(ctx context.Context) (int64, error) {
			_, err := f.db.Other.Exec(ctx, `UPDATE auth_member_access SET allowed=false, revision=8 WHERE member_id=$1::text::bigint`, ownerID)
			prepared = err == nil
			return requestID, err
		})
	if err != nil {
		t.Fatal(err)
	}
	defer close()

	receipt, err := admit(f.context, authority.request(t, deleteScope), deletionInput)
	if !errors.Is(err, bookdelete.ErrAuthorityDenied) || receipt.ID != 0 || !prepared || authority.calls.Load() != 1 {
		t.Fatalf("Book deletion did not recheck Member after ID preparation: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)
}

func TestBookDeletionIngressKeepsIDPreparationFailureSeparate(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	admit, close, err := bootstrap.NewBookDeletionIngress(f.db.Pool, f.runner, authority.options,
		func(context.Context) (int64, error) { return 0, database.ErrCommitUnknown })
	if err != nil {
		t.Fatal(err)
	}
	defer close()

	receipt, err := admit(f.context, authority.request(t, deleteScope), deletionInput)
	if err != bookdelete.ErrUnavailable || receipt.ID != 0 {
		t.Fatalf("allocator commit was confused with Book deletion commit: %+v, %v", receipt, err)
	}
	f.assertNoAdmission(t)
}

func TestBookDeletionIngressRecoversUnknownCommitWithSameKey(t *testing.T) {
	f := setupRunMembershipGuard(t)
	authority := newDeletionAuthority(t)
	var allocations int
	var wire *postgres.CommitWire
	var fault *postgres.CommitFaultConn
	config := f.db.Pool.Config()
	config.ConnConfig.Tracer = queryStart(func(data pgx.TraceQueryStartData) {
		if data.SQL == "commit" && allocations == 1 && fault == nil {
			fault = wire.Arm(postgres.CommitResponseHidden, nil)
		}
	})
	wire = postgres.OpenCommitWire(t, f.context, config)
	db := f.db
	db.Pool = wire.Pool
	broken := bindFixture(t, f.context, db)
	nextID := func(context.Context) (int64, error) {
		allocations++
		return requestID, nil
	}
	admit, closeBroken, err := bootstrap.NewBookDeletionIngress(wire.Pool, broken.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBroken()

	request := authority.request(t, deleteScope)
	first, err := admit(f.context, request, deletionInput)
	if err != bookdelete.ErrOutcomeUnknown || first.ID != 0 || fault == nil || fault.Tag() != "COMMIT" {
		t.Fatalf("lost business commit response did not report an unknown outcome: %+v, %v", first, err)
	}
	retry, closeRetry, err := bootstrap.NewBookDeletionIngress(f.db.Pool, f.runner, authority.options, nextID)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRetry()

	recovered, err := retry(f.context, request, deletionInput)
	if err != nil || recovered.ID != requestID || recovered.Generation != 1 || allocations != 1 {
		t.Fatalf("same key failed to replay the committed deletion: %+v, %v", recovered, err)
	}
}
