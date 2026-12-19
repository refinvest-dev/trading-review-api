package delegation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/sessiondelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

type sessionDeleteFixture struct {
	options delegation.Options
	checks  int
	decodes int
	runs    []sessiondelete.Command
	revs    []int64
}

func newSessionDeleteFixture(t *testing.T) *sessionDeleteFixture {
	t.Helper()
	f := &sessionDeleteFixture{options: options(t, new(int))}
	check := f.options.Check
	f.options.Check = func(ctx context.Context, e authority.Expected) (authority.Decision, error) {
		f.checks++
		decision, err := check(ctx, e)
		decision.PolicyRevision = "7"
		return decision, err
	}
	f.options.DeleteImportSession = func(_ context.Context, cmd sessiondelete.Command, revision int64) (sessiondelete.Receipt, error) {
		f.runs, f.revs = append(f.runs, cmd), append(f.revs, revision)
		return sessiondelete.Receipt{ID: 5, SessionID: cmd.SessionID}, nil
	}
	f.options.Callers = []delegation.Caller{{
		ID: "core-api", Credentials: []string{credential}, DeleteImportSessionAllowed: true,
	}}
	return f
}

func (f *sessionDeleteFixture) decode() (sessiondelete.Input, error) {
	f.decodes++
	return sessiondelete.Input{SessionID: 101, Key: "session-delete"}, nil
}

func deleteSessionToken(t *testing.T, audience, scope string) owneradmission.Request {
	t.Helper()
	return owneradmission.Request{ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
		c["aud"], c["scope"] = audience, scope
	})}
}

func TestSessionDeleteUsesItsOwnProfileAndCurrentRevision(t *testing.T) {
	f := newSessionDeleteFixture(t)
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteSessionToken(t, authority.ImportAudience, authority.ImportSessionDeleteScope)
	receipt, err := gate.DeleteImportSessionInput(context.Background(), request, f.decode)
	if err != nil || receipt.ID != 5 || f.checks != 1 || f.decodes != 1 || len(f.runs) != 1 {
		t.Fatalf("authorized ImportSession delete did not run once: %+v, %v", receipt, err)
	}
	want := sessiondelete.Command{OwnerID: 9007199254740993, SessionID: 101, Key: "session-delete"}
	if f.runs[0] != want || f.revs[0] != 7 {
		t.Fatalf("owner and revision must come from the verified decision: %+v %d", f.runs[0], f.revs[0])
	}
}

func TestSessionDeleteRejectsOtherScopesBeforeAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, audience, scope string
		want                  error
	}{
		{"upload", authority.ImportAudience, authority.ImportArtifactUploadScope, owneradmission.ErrForbidden},
		{"create", authority.ImportAudience, authority.ImportCreateScope, owneradmission.ErrForbidden},
		{"session read", authority.ImportAudience, authority.ImportSessionGetScope, owneradmission.ErrForbidden},
		{"raw artifact delete", authority.ImportAudience, authority.ImportArtifactDeleteScope, owneradmission.ErrForbidden},
		{"book delete", authority.ImportAudience, authority.BookDeleteScope, owneradmission.ErrForbidden},
		{"account delete", authority.ImportAudience, authority.AccountDeleteScope, owneradmission.ErrForbidden},
		{"account-book audience", authority.AccountBookWriteAudience, authority.ImportSessionDeleteScope, owneradmission.ErrDelegation},
		{"metadata", authority.Audience, authority.Scope, owneradmission.ErrDelegation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessionDeleteFixture(t)
			gate, err := delegation.New(f.options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(gate.Close)

			_, err = gate.DeleteImportSessionInput(context.Background(), deleteSessionToken(t, tc.audience, tc.scope), f.decode)
			if !errors.Is(err, tc.want) || f.checks != 0 || f.decodes != 0 || len(f.runs) != 0 {
				t.Fatalf("scope %q reached authority or the delete: %v", tc.scope, err)
			}
		})
	}
}

func TestSessionDeleteScopeDoesNotOpenOtherOperations(t *testing.T) {
	f := newSessionDeleteFixture(t)
	f.options.UploadArtifact = nil
	calls := 0
	f.options.Account = func(context.Context, ownerquery.Request) (ownerquery.Account, error) {
		calls++
		return ownerquery.Account{}, nil
	}
	f.options.Book = func(context.Context, ownerquery.Request) (ownerquery.Book, error) {
		calls++
		return ownerquery.Book{}, nil
	}
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteSessionToken(t, authority.ImportAudience, authority.ImportSessionDeleteScope)
	if _, err := gate.AccountInput(context.Background(), request, func() (string, error) { return "1", nil }); err == nil || calls != 0 {
		t.Fatalf("a ImportSession delete delegation read an Account: %v", err)
	}
}

func TestSessionDeleteRequiresItsOwnCallerPermission(t *testing.T) {
	f := newSessionDeleteFixture(t)
	f.options.Callers[0].DeleteImportSessionAllowed = false
	f.options.Callers[0].ReadAllowed = true
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteSessionToken(t, authority.ImportAudience, authority.ImportSessionDeleteScope)
	_, err = gate.DeleteImportSessionInput(context.Background(), request, f.decode)
	if !errors.Is(err, owneradmission.ErrForbidden) || f.checks != 0 || len(f.runs) != 0 {
		t.Fatalf("another permission opened ImportSession delete: %v", err)
	}
}

func TestSessionDeletePermissionNeedsCapabilityAndCoreCaller(t *testing.T) {
	f := newSessionDeleteFixture(t)
	f.options.Callers[0].ID = "gateway"
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("an unsupported caller received ImportSession delete: %v", err)
	}

	f = newSessionDeleteFixture(t)
	f.options.DeleteImportSession = nil
	f.options.Account = func(context.Context, ownerquery.Request) (ownerquery.Account, error) {
		return ownerquery.Account{}, nil
	}
	f.options.Book = func(context.Context, ownerquery.Request) (ownerquery.Book, error) { return ownerquery.Book{}, nil }
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("a permission without its capability was accepted: %v", err)
	}
}

func TestSessionDeleteKeepsUnknownOutcomeAfterDeadline(t *testing.T) {
	f := newSessionDeleteFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.options.DeleteImportSession = func(context.Context, sessiondelete.Command, int64) (sessiondelete.Receipt, error) {
		cancel()
		return sessiondelete.Receipt{}, sessiondelete.ErrOutcomeUnknown
	}
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteSessionToken(t, authority.ImportAudience, authority.ImportSessionDeleteScope)
	_, err = gate.DeleteImportSessionInput(ctx, request, f.decode)
	if !errors.Is(err, sessiondelete.ErrOutcomeUnknown) {
		t.Fatalf("a lost commit answer was replaced by the cancellation: %v", err)
	}
}
