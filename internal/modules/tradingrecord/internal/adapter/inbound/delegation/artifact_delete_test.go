package delegation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactdelete"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

type artifactDeleteFixture struct {
	options delegation.Options
	checks  int
	decodes int
	runs    []artifactdelete.Command
	revs    []int64
}

func newArtifactDeleteFixture(t *testing.T) *artifactDeleteFixture {
	t.Helper()
	f := &artifactDeleteFixture{options: options(t, new(int))}
	check := f.options.Check
	f.options.Check = func(ctx context.Context, e authority.Expected) (authority.Decision, error) {
		f.checks++
		decision, err := check(ctx, e)
		decision.PolicyRevision = "7"
		return decision, err
	}
	f.options.DeleteArtifact = func(_ context.Context, cmd artifactdelete.Command, revision int64) (artifactdelete.Receipt, error) {
		f.runs, f.revs = append(f.runs, cmd), append(f.revs, revision)
		return artifactdelete.Receipt{ID: 5, ArtifactID: cmd.ArtifactID}, nil
	}
	f.options.Callers = []delegation.Caller{{
		ID: "core-api", Credentials: []string{credential}, DeleteArtifactAllowed: true,
	}}
	return f
}

func (f *artifactDeleteFixture) decode() (artifactdelete.Input, error) {
	f.decodes++
	return artifactdelete.Input{ArtifactID: 201, Key: "raw-delete"}, nil
}

func deleteArtifactToken(t *testing.T, audience, scope string) owneradmission.Request {
	t.Helper()
	return owneradmission.Request{ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
		c["aud"], c["scope"] = audience, scope
	})}
}

func TestRawArtifactDeleteUsesItsOwnProfileAndCurrentRevision(t *testing.T) {
	f := newArtifactDeleteFixture(t)
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteArtifactToken(t, authority.ImportAudience, authority.ImportArtifactDeleteScope)
	receipt, err := gate.DeleteArtifactInput(context.Background(), request, f.decode)
	if err != nil || receipt.ID != 5 || f.checks != 1 || f.decodes != 1 || len(f.runs) != 1 {
		t.Fatalf("authorized Raw-only delete did not run once: %+v, %v", receipt, err)
	}
	want := artifactdelete.Command{OwnerID: 9007199254740993, ArtifactID: 201, Key: "raw-delete"}
	if f.runs[0] != want || f.revs[0] != 7 {
		t.Fatalf("owner and revision must come from the verified decision: %+v %d", f.runs[0], f.revs[0])
	}
}

func TestRawArtifactDeleteRejectsOtherScopesBeforeAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, audience, scope string
		want                  error
	}{
		{"upload", authority.ImportAudience, authority.ImportArtifactUploadScope, owneradmission.ErrForbidden},
		{"create", authority.ImportAudience, authority.ImportCreateScope, owneradmission.ErrForbidden},
		{"session read", authority.ImportAudience, authority.ImportSessionGetScope, owneradmission.ErrForbidden},
		{"book delete", authority.ImportAudience, authority.BookDeleteScope, owneradmission.ErrForbidden},
		{"account delete", authority.ImportAudience, authority.AccountDeleteScope, owneradmission.ErrForbidden},
		{"account-book audience", authority.AccountBookWriteAudience, authority.ImportArtifactDeleteScope, owneradmission.ErrDelegation},
		{"metadata", authority.Audience, authority.Scope, owneradmission.ErrDelegation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newArtifactDeleteFixture(t)
			gate, err := delegation.New(f.options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(gate.Close)

			_, err = gate.DeleteArtifactInput(context.Background(), deleteArtifactToken(t, tc.audience, tc.scope), f.decode)
			if !errors.Is(err, tc.want) || f.checks != 0 || f.decodes != 0 || len(f.runs) != 0 {
				t.Fatalf("scope %q reached authority or the delete: %v", tc.scope, err)
			}
		})
	}
}

func TestRawArtifactDeleteScopeDoesNotOpenOtherOperations(t *testing.T) {
	f := newArtifactDeleteFixture(t)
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

	request := deleteArtifactToken(t, authority.ImportAudience, authority.ImportArtifactDeleteScope)
	if _, err := gate.AccountInput(context.Background(), request, func() (string, error) { return "1", nil }); err == nil || calls != 0 {
		t.Fatalf("a Raw-only delete delegation read an Account: %v", err)
	}
}

func TestRawArtifactDeleteRequiresItsOwnCallerPermission(t *testing.T) {
	f := newArtifactDeleteFixture(t)
	f.options.Callers[0].DeleteArtifactAllowed = false
	f.options.Callers[0].ReadAllowed = true
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteArtifactToken(t, authority.ImportAudience, authority.ImportArtifactDeleteScope)
	_, err = gate.DeleteArtifactInput(context.Background(), request, f.decode)
	if !errors.Is(err, owneradmission.ErrForbidden) || f.checks != 0 || len(f.runs) != 0 {
		t.Fatalf("another permission opened Raw-only delete: %v", err)
	}
}

func TestRawArtifactDeletePermissionNeedsCapabilityAndCoreCaller(t *testing.T) {
	f := newArtifactDeleteFixture(t)
	f.options.Callers[0].ID = "gateway"
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("an unsupported caller received Raw-only delete: %v", err)
	}

	f = newArtifactDeleteFixture(t)
	f.options.DeleteArtifact = nil
	f.options.Account = func(context.Context, ownerquery.Request) (ownerquery.Account, error) {
		return ownerquery.Account{}, nil
	}
	f.options.Book = func(context.Context, ownerquery.Request) (ownerquery.Book, error) { return ownerquery.Book{}, nil }
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("a permission without its capability was accepted: %v", err)
	}
}

func TestRawArtifactDeleteKeepsUnknownOutcomeAfterDeadline(t *testing.T) {
	f := newArtifactDeleteFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.options.DeleteArtifact = func(context.Context, artifactdelete.Command, int64) (artifactdelete.Receipt, error) {
		cancel()
		return artifactdelete.Receipt{}, artifactdelete.ErrOutcomeUnknown
	}
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := deleteArtifactToken(t, authority.ImportAudience, authority.ImportArtifactDeleteScope)
	_, err = gate.DeleteArtifactInput(ctx, request, f.decode)
	if !errors.Is(err, artifactdelete.ErrOutcomeUnknown) {
		t.Fatalf("a lost commit answer was replaced by the cancellation: %v", err)
	}
}
