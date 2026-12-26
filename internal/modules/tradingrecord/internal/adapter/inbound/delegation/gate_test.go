package delegation_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

const issuer = "https://issuer.invalid/delegation"
const credential = "A000000000000000000000000000000000000000000"
const now int64 = 1794096000

var keys struct {
	sync.Once
	key *rsa.PrivateKey
	err error
}

func key(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	keys.Do(func() { keys.key, keys.err = rsa.GenerateKey(rand.Reader, 2048) })
	if keys.err != nil {
		t.Fatal("test RSA generation failed")
	}
	return keys.key
}

func claims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": issuer, "aud": authority.Audience, "sub": "9007199254740993", "act": map[string]string{"sub": "core-api"},
		"scope": authority.Scope, "iat": now, "nbf": now, "exp": now + 60, "jti": "test-jti",
	}
}

func token(t *testing.T, update func(jwt.MapClaims)) string {
	t.Helper()
	fields := claims()
	if update != nil {
		update(fields)
	}
	signed := jwt.NewWithClaims(jwt.SigningMethodRS256, fields)
	signed.Header["typ"], signed.Header["kid"] = "refinvest-user-delegation+jwt", "k1"
	value, err := signed.SignedString(key(t))
	if err != nil {
		t.Fatal("test signing failed")
	}
	return value
}

func options(t *testing.T, calls *int) delegation.Options {
	t.Helper()
	return delegation.Options{
		Keys:    []delegation.Key{{Issuer: issuer, KID: "k1", Public: &key(t).PublicKey}},
		Callers: []delegation.Caller{{ID: "core-api", Credentials: []string{credential}, ReadAllowed: true}},
		Now:     func() time.Time { return time.Unix(now, 0) }, Timeout: time.Second, MaxInFlight: 2,
		Check: func(_ context.Context, e authority.Expected) (authority.Decision, error) {
			return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
		},
		Account: func(_ context.Context, q ownerquery.Request) (ownerquery.Account, error) {
			(*calls)++
			return ownerquery.Account{ID: q.ResourceID}, nil
		},
		Book: func(_ context.Context, q ownerquery.Request) (ownerquery.Book, error) {
			(*calls)++
			return ownerquery.Book{ID: q.ResourceID}, nil
		},
	}
}

func TestProfileBeforeAuthorityAndQueries(t *testing.T) {
	for name, change := range map[string]func(jwt.MapClaims){
		"audience array":  func(c jwt.MapClaims) { c["aud"] = []string{authority.Audience} },
		"wrong scope":     func(c jwt.MapClaims) { c["scope"] = "write" },
		"wrong actor":     func(c jwt.MapClaims) { c["act"] = map[string]string{"sub": "gateway"} },
		"role":            func(c jwt.MapClaims) { c["role"] = "ADMIN" },
		"long TTL":        func(c jwt.MapClaims) { c["exp"] = now + 61 },
		"numeric subject": func(c jwt.MapClaims) { c["sub"] = 9007199254740993 },
		"fraction time":   func(c jwt.MapClaims) { c["iat"] = 1.5 },
		"string time":     func(c jwt.MapClaims) { c["iat"] = "1794096000" },
	} {
		t.Run(name, func(t *testing.T) {
			queryCalls, authorityCalls := 0, 0
			o := options(t, &queryCalls)
			o.Check = func(context.Context, authority.Expected) (authority.Decision, error) {
				authorityCalls++
				return authority.Decision{}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal("setup failed")
			}
			_, err = gate.Account(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: token(t, change), ResourceID: "1"})
			if !errors.Is(err, owneradmission.ErrDelegation) || queryCalls != 0 || authorityCalls != 0 {
				t.Fatal("invalid profile crossed admission")
			}
		})
	}
}

func TestFreshAuthorityDenialMismatchExpiryAndCancellationBlockQuery(t *testing.T) {
	for _, kind := range []string{"deny", "unavailable", "identity", "revision", "expiry", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			o := options(t, &calls)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			clock := now
			o.Now = func() time.Time { return time.Unix(clock, 0) }
			want := owneradmission.ErrAuthorityUnavailable
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				switch kind {
				case "deny":
					return authority.Decision{}, owneradmission.ErrMemberDenied
				case "unavailable":
					return authority.Decision{}, fmt.Errorf("sensitive raw failure")
				case "identity":
					return authority.Decision{MemberID: "2", PolicyRevision: "1"}, nil
				case "revision":
					return authority.Decision{MemberID: e.Subject, PolicyRevision: "01"}, nil
				case "expiry":
					clock = now + 65
				case "cancel":
					cancel()
				}
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			}
			switch kind {
			case "deny":
				want = owneradmission.ErrMemberDenied
			case "expiry":
				want = owneradmission.ErrDelegation
			case "cancel":
				want = context.Canceled
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal("setup failed")
			}
			view, err := gate.Account(ctx, owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil), ResourceID: "1"})
			if !errors.Is(err, want) || calls != 0 || view.ID != "" {
				t.Fatal("failed authority released a query")
			}
		})
	}
}

func TestSnapshotCloseAndCredentialScope(t *testing.T) {
	calls := 0
	o := options(t, &calls)
	o.Keys[0].Public = &rsa.PublicKey{N: new(big.Int).Set(o.Keys[0].Public.N), E: o.Keys[0].Public.E}
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal("setup failed")
	}
	o.Callers[0].Credentials[0] = "B000000000000000000000000000000000000000000"
	o.Keys[0].Public.N.SetInt64(1)
	request := owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil), ResourceID: "1"}
	if _, err := gate.Account(context.Background(), request); err != nil || calls != 1 {
		t.Fatal("caller mutated the prepared snapshot")
	}
	encoded, _ := json.Marshal(request)
	if strings.Contains(string(encoded), credential) || strings.Contains(fmt.Sprintf("%#v", request), request.Delegation) {
		t.Fatal("credentials escaped request redaction")
	}
	gate.Close()
	if _, err := gate.Account(context.Background(), request); !errors.Is(err, owneradmission.ErrUnavailable) || calls != 1 {
		t.Fatal("closed capability admitted request")
	}
}

func TestServiceAndCallerChecksPrecedeAuthority(t *testing.T) {
	for _, kind := range []string{"unknown credential", "malformed credential", "caller denied"} {
		t.Run(kind, func(t *testing.T) {
			calls, probes := 0, 0
			o := options(t, &calls)
			o.Check = func(context.Context, authority.Expected) (authority.Decision, error) {
				probes++
				return authority.Decision{}, nil
			}
			request := owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil)}
			want := owneradmission.ErrService
			switch kind {
			case "unknown credential":
				request.ServiceCredential = strings.Repeat("B", 43)
			case "malformed credential":
				request.ServiceCredential = "bad"
			case "caller denied":
				o.Callers[0].ReadAllowed = false
				want = owneradmission.ErrForbidden
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := gate.Book(context.Background(), request); !errors.Is(err, want) || calls != 0 || probes != 0 {
				t.Fatal("untrusted caller crossed admission")
			}
		})
	}
}

func TestCapacityHasNoWaitingQueueAndCancellationBlocksQuery(t *testing.T) {
	calls := 0
	o := options(t, &calls)
	o.MaxInFlight = 1
	entered := make(chan struct{})
	o.Check = func(ctx context.Context, _ authority.Expected) (authority.Decision, error) {
		close(entered)
		<-ctx.Done()
		return authority.Decision{}, ctx.Err()
	}
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal(err)
	}
	request := owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil), ResourceID: "1"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := gate.Account(ctx, request)
		done <- err
	}()
	<-entered

	_, rejected := gate.Book(context.Background(), request)
	cancel()
	finished := <-done
	if !errors.Is(rejected, owneradmission.ErrUnavailable) || !errors.Is(finished, context.Canceled) || calls != 0 {
		t.Fatal("capacity/cancellation crossed query boundary")
	}
	gate.Close()
}

func TestQueryCancellationAndUnsafeErrorsNeverReturnPayload(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		calls := 0
		o := options(t, &calls)
		ctx, cancel := context.WithCancel(context.Background())
		o.Account = func(context.Context, ownerquery.Request) (ownerquery.Account, error) {
			if canceled {
				cancel()
				return ownerquery.Account{ID: "secret"}, nil
			}
			return ownerquery.Account{ID: "secret"}, fmt.Errorf("driver secret")
		}
		gate, err := delegation.New(o)
		if err != nil {
			t.Fatal(err)
		}
		view, err := gate.Account(ctx, owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil)})
		cancel()
		want := ownerquery.ErrUnavailable
		if canceled {
			want = context.Canceled
		}
		if !errors.Is(err, want) || view.ID != "" {
			t.Fatal("unsafe query result escaped")
		}
	}
}

func TestInvalidPreparationNeverProducesCapability(t *testing.T) {
	for name, change := range map[string]func(*delegation.Options){
		"missing verifier key": func(o *delegation.Options) { o.Keys = nil },
		"duplicate key":        func(o *delegation.Options) { o.Keys = append(o.Keys, o.Keys[0]) },
		"weak exponent": func(o *delegation.Options) {
			copy := *o.Keys[0].Public
			copy.E = 3
			o.Keys[0].Public = &copy
		},
		"duplicate credential": func(o *delegation.Options) { o.Callers[0].Credentials = []string{credential, credential} },
		"invalid caller":       func(o *delegation.Options) { o.Callers[0].ID = "Core" },
		"missing authority":    func(o *delegation.Options) { o.Check = nil },
		"missing clock":        func(o *delegation.Options) { o.Now = nil },
		"missing query":        func(o *delegation.Options) { o.Book = nil },
		"no operation":         func(o *delegation.Options) { o.Account, o.Book = nil, nil },
		"unbounded deadline":   func(o *delegation.Options) { o.Timeout = 0 },
		"unbounded capacity":   func(o *delegation.Options) { o.MaxInFlight = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			o := options(t, &calls)
			change(&o)
			if gate, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) || gate != nil {
				t.Fatal("invalid assembly produced an ingress")
			}
		})
	}
}

func TestInputDecoderRunsAfterAuthorityAndCannotReleaseInvalidQuery(t *testing.T) {
	for _, kind := range []string{"valid", "invalid", "service", "authority"} {
		t.Run(kind, func(t *testing.T) {
			calls, probes, decoded := 0, 0, false
			o := options(t, &calls)
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				probes++
				if decoded {
					t.Error("input decoded before authority")
				}
				if kind == "authority" {
					return authority.Decision{}, owneradmission.ErrMemberDenied
				}
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			request := owneradmission.Request{ServiceCredential: credential, Delegation: token(t, nil)}
			if kind == "service" {
				request.ServiceCredential = "bad"
			}
			view, err := gate.AccountInput(context.Background(), request, func() (string, error) {
				decoded = true
				if probes != 1 {
					t.Error("missing fresh authority before decode")
				}
				if kind == "invalid" {
					return "", ownerquery.ErrInvalidArgument
				}
				return "123", nil
			})
			if kind == "valid" {
				if err != nil || view.ID != "123" || calls != 1 || !decoded {
					t.Fatal("valid decoder did not reach query")
				}
			} else if calls != 0 || view.ID != "" || err == nil || (kind != "invalid" && decoded) {
				t.Fatal("failed admission/input crossed query boundary")
			}
		})
	}
}
