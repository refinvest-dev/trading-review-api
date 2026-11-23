package memberauthority_test

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/authority"
	"github.com/refinvest-dev/trading-review-api/experiments/memberauthority/internal/ingress"
)

type kotlinIssuerVectors struct {
	SchemaVersion int    `json:"schemaVersion"`
	TestOnly      bool   `json:"testOnly"`
	Producer      string `json:"producer"`
	Issuer        string `json:"issuer"`
	IssuedAt      int64  `json:"issuedAt"`
	Keys          []struct {
		KID string `json:"kid"`
		N   string `json:"n"`
		E   int    `json:"e"`
	} `json:"keys"`
	Cases []struct {
		Name     string `json:"name"`
		Token    string `json:"token"`
		Now      int64  `json:"now"`
		Allowed  bool   `json:"allowed"`
		MemberID string `json:"memberId"`
	} `json:"cases"`
}

func TestKotlinIssuerInterop(t *testing.T) {
	t.Run("committed public vectors", func(t *testing.T) {
		checkKotlinIssuerVectors(t, "testdata/kotlin-issuer-vectors.json")
	})

	// Optional local compatibility input, never read by production API/Worker.
	// CI without this input validates only the committed Core-generated public snapshot.
	if path := os.Getenv("TRADING_REVIEW_KOTLIN_DELEGATION_VECTOR"); path != "" {
		t.Run("fresh Core artifact", func(t *testing.T) {
			checkKotlinIssuerVectors(t, path)
		})
	}
}

func checkKotlinIssuerVectors(t *testing.T, path string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal("cannot open Kotlin interop vectors")
	}
	defer file.Close()

	decoder := json.NewDecoder(io.LimitReader(file, 128*1024))
	decoder.DisallowUnknownFields()
	var vectors kotlinIssuerVectors
	if err := decoder.Decode(&vectors); err != nil {
		t.Fatal("invalid Kotlin interop vector structure")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || vectors.SchemaVersion != 1 || !vectors.TestOnly ||
		vectors.Producer != "Core IssueOwnerQueryDelegationService + NimbusOwnerQueryDelegationSigner" ||
		vectors.Issuer != "https://issuer.invalid/delegation" || vectors.IssuedAt <= 0 ||
		len(vectors.Keys) != 2 || len(vectors.Cases) != 18 {
		t.Fatal("unexpected Kotlin interop vector metadata")
	}

	keys := make([]ingress.Key, 0, len(vectors.Keys))
	for _, key := range vectors.Keys {
		modulus, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil {
			t.Fatal("invalid public modulus in Kotlin fixture")
		}

		keys = append(keys, ingress.Key{
			Issuer: vectors.Issuer,
			KID:    key.KID,
			Public: &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: key.E},
		})
	}

	const credential = "test-only-core-service-credential-00000000000000"
	accepted := 0
	for _, tc := range vectors.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			calls := 0
			gate, err := ingress.New(ingress.Options{
				Keys: keys,
				Callers: []ingress.Caller{{
					ID:          "core-api",
					Credentials: []string{credential},
					ReadAllowed: true,
				}},
				Now: func() time.Time { return time.Unix(tc.Now, 0) },
				CheckAuthority: func(_ context.Context, expected authority.Expected) (authority.Decision, error) {
					calls++
					if expected.Delegation != tc.Token || expected.Subject != tc.MemberID ||
						expected.Actor != "core-api" || expected.Issuer != vectors.Issuer ||
						expected.Audience != authority.Audience || expected.Scope != authority.Scope ||
						expected.JTI != "test-only-kotlin-jti" || expected.ExpiresAt != vectors.IssuedAt+60 {
						t.Fatal("Kotlin token identity did not bind to the expected authority input")
					}

					return authority.Decision{MemberID: expected.Subject, PolicyRevision: "1"}, nil
				},
			})
			if err != nil {
				t.Fatal("cannot prepare Kotlin interop gate")
			}

			decision, err := gate.Check(context.Background(), credential, tc.Token)

			if tc.Allowed {
				accepted++
				if err != nil || decision.MemberID != tc.MemberID || calls != 1 {
					t.Fatal("valid Kotlin issuer token was not admitted once")
				}
			} else if !errors.Is(err, ingress.ErrDelegation) || calls != 0 {
				t.Fatal("invalid Kotlin vector was not rejected before authority")
			}
		})
	}

	if accepted != 4 {
		t.Fatal("Kotlin fixture must include four successful boundary cases")
	}
}
