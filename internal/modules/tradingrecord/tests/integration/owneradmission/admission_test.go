package owneradmission_test

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/bootstrap"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/platform/database"
	fixture "github.com/refinvest-dev/trading-review-api/internal/testsupport/accountbook"
)

const serviceCredential = "A000000000000000000000000000000000000000000"
const coreCredential = "B000000000000000000000000000000000000000000"
const accountID = "9223372036854775806"
const bookID = "9223372036854775807"

type vectors struct {
	Issuer   string `json:"issuer"`
	IssuedAt int64  `json:"issuedAt"`
	Keys     []struct {
		KID, N string
		E      int
	} `json:"keys"`
	Cases []struct {
		Name, Token, MemberID string
		Now                   int64
		Allowed               bool
	} `json:"cases"`
}

func load(t *testing.T) vectors {
	t.Helper()
	data, err := os.ReadFile("testdata/kotlin-issuer-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		VectorSha256 string `json:"vectorSha256"`
	}
	source, err := os.ReadFile("testdata/KOTLIN_ISSUER_SOURCE.json")
	if err != nil || json.Unmarshal(source, &manifest) != nil {
		t.Fatal("source manifest unavailable")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != manifest.VectorSha256 {
		t.Fatal("pinned Kotlin bytes changed")
	}
	var v vectors
	if json.Unmarshal(data, &v) != nil || len(v.Cases) != 18 || len(v.Keys) != 2 {
		t.Fatal("invalid Kotlin fixture")
	}
	return v
}

// This server is a TLS contract fixture, not a running Core endpoint/Member database.
type authorityTrace struct {
	parent, state, baggage string
}

type authorityFixture struct {
	trace       atomic.Pointer[authorityTrace]
	server      *httptest.Server
	deny        atomic.Bool
	calls       atomic.Int32
	beforeReply atomic.Pointer[func()]
}

func newAuthority(t *testing.T) *authorityFixture {
	t.Helper()
	a := &authorityFixture{}
	a.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.calls.Add(1)
		a.trace.Store(&authorityTrace{r.Header.Get("Traceparent"), r.Header.Get("Tracestate"), r.Header.Get("Baggage")})
		var body struct{ Delegation, ExpectedActor, CheckID string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.Header.Get("Authorization") != "Bearer "+coreCredential {
			t.Error("invalid Core request")
			w.WriteHeader(400)
			return
		}
		parts := splitClaims(body.Delegation)
		if parts == nil {
			t.Error("invalid delegated token reached authority")
			w.WriteHeader(400)
			return
		}
		hash := sha256.Sum256([]byte(body.Delegation))
		reply := map[string]any{
			"active": !a.deny.Load(), "checkId": body.CheckID, "tokenSha256": hex.EncodeToString(hash[:]),
			"checkedAt": "2026-11-08T00:00:00Z",
		}
		if !a.deny.Load() {
			for _, field := range []string{"sub", "iss", "aud", "scope", "jti", "exp"} {
				reply[field] = parts[field]
			}
			reply["actor"], reply["policyRevision"] = body.ExpectedActor, "1"
		}
		if hook := a.beforeReply.Load(); hook != nil {
			(*hook)()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(a.server.Close)
	return a
}

func options(t *testing.T, v vectors, a *authorityFixture, now int64) tradingrecord.OwnerQueryAdmissionOptions {
	t.Helper()
	ca := x509.NewCertPool()
	ca.AddCert(a.server.Certificate())
	o := tradingrecord.OwnerQueryAdmissionOptions{
		Callers: []tradingrecord.OwnerQueryCaller{{ID: "core-api", Credentials: []string{serviceCredential}, ReadAllowed: true}},
		Now:     func() time.Time { return time.Unix(now, 0) }, RequestTimeout: 3 * time.Second, MaxInFlight: 2,
		AuthorityEndpoint: a.server.URL + "/internal/trading-review/v1/delegations/check", AuthorityRootCAs: ca,
		AuthorityCredential: func(context.Context) (string, error) { return coreCredential, nil },
		AuthorityTimeout:    time.Second, AuthorityConnections: 2,
	}
	for _, key := range v.Keys {
		n, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil {
			t.Fatal(err)
		}
		o.Keys = append(o.Keys, tradingrecord.OwnerQueryVerificationKey{
			Issuer: v.Issuer, KID: key.KID, Public: &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: key.E},
		})
	}
	return o
}

func TestKotlinIssuerVectorsThroughProductionCompositionAndTLS(t *testing.T) {
	v := load(t)
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			a := newAuthority(t)
			queries := 0
			account := func(_ context.Context, r ownerquery.Request) (ownerquery.Account, error) {
				queries++
				if r.OwnerID != c.MemberID {
					t.Error("verified bigint subject lost or overridden")
				}
				return ownerquery.Account{ID: r.ResourceID}, nil
			}
			book := func(context.Context, ownerquery.Request) (ownerquery.Book, error) {
				t.Error("wrong query selected")
				return ownerquery.Book{}, nil
			}
			q, close, err := tradingrecord.NewOwnerQueryAdmission(options(t, v, a, c.Now), account, book)
			if err != nil {
				t.Fatal(err)
			}
			defer close()
			view, err := q.Account(context.Background(), owneradmission.Request{ServiceCredential: serviceCredential, Delegation: c.Token, ResourceID: accountID})
			if c.Allowed {
				if err != nil || view.ID != accountID || queries != 1 || a.calls.Load() != 1 {
					t.Fatal("valid Kotlin token failed production gate", err)
				}
			} else if !errors.Is(err, owneradmission.ErrDelegation) || view.ID != "" || queries != 0 || a.calls.Load() != 0 {
				t.Fatal("invalid Kotlin token crossed signature/profile gate")
			}
		})
	}
}

func TestAuthenticatedQueriesRecheckAuthorityAndCurrentPostgresGuard(t *testing.T) {
	v := load(t)
	c := v.Cases[0]
	if !c.Allowed || c.MemberID != "9007199254740993" {
		t.Fatal("expected pinned large-ID fixture")
	}
	a := newAuthority(t)
	db := fixture.Open(t)
	runner, err := database.NewRunner(db.Pool, database.Options{CleanupTimeout: time.Second, ObserveCleanup: func(error) {}})
	if err != nil {
		t.Fatal(err)
	}
	q, close, err := bootstrap.NewAuthenticatedOwnerQueries(db.Pool, runner, options(t, v, a, c.Now))
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	ctx := context.Background()
	request := owneradmission.Request{ServiceCredential: serviceCredential, Delegation: c.Token, ResourceID: accountID}
	if view, err := q.Account(ctx, request); err != nil || view.ID != accountID {
		t.Fatal("authenticated Account did not use actual DB", err)
	}
	request.ResourceID = bookID
	if view, err := q.Book(ctx, request); err != nil || view.ID != bookID {
		t.Fatal("authenticated Book failed", err)
	}
	request.ResourceID = "302"
	if view, err := q.Book(ctx, request); !errors.Is(err, ownerquery.ErrNotFound) || view.ID != "" {
		t.Fatal("foreign owner leaked through authenticated query")
	}
	request.ResourceID = bookID
	a.deny.Store(true)
	if _, err := q.Book(ctx, request); !errors.Is(err, owneradmission.ErrMemberDenied) || a.calls.Load() != 4 {
		t.Fatal("prior allow cached across authority revocation")
	}
	a.deny.Store(false)
	// Commit a parent Guard change while authority I/O is in progress. Query must start afterwards.
	hook := func() {
		if _, err := db.Other.Exec(ctx, `UPDATE trading_accounts SET status='DELETION_PENDING',deletion_generation=1 WHERE id=9223372036854775806`); err != nil {
			t.Error(err)
		}
	}
	a.beforeReply.Store(&hook)
	if view, err := q.Book(ctx, request); !errors.Is(err, ownerquery.ErrDeleted) || view.ID != "" {
		t.Fatal("authority allow bypassed committed parent Guard")
	}
}
