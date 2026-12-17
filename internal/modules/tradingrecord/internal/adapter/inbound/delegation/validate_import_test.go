package delegation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importsession"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importvalidate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

type validateFixture struct {
	options delegation.Options
	checks  int
	decodes int
	runs    []importvalidate.Command
}

func newValidateFixture(t *testing.T) *validateFixture {
	t.Helper()
	f := &validateFixture{options: options(t, new(int))}
	check := f.options.Check
	f.options.Check = func(ctx context.Context, e authority.Expected) (authority.Decision, error) {
		f.checks++
		decision, err := check(ctx, e)
		decision.PolicyRevision = "7"
		return decision, err
	}
	f.options.ValidateImport = func(_ context.Context, cmd importvalidate.Command) (importsession.SessionView, error) {
		f.runs = append(f.runs, cmd)
		return importsession.SessionView{ID: "1", Status: "VALIDATING"}, nil
	}
	f.options.Callers = []delegation.Caller{{ID: "core-api", Credentials: []string{credential}, ValidateImportAllowed: true}}
	return f
}

func (f *validateFixture) decode() (importvalidate.Command, error) {
	f.decodes++
	return importvalidate.Command{SessionID: 55, Key: "validate-key", Target: `{"a":"b"}`}, nil
}

func validateToken(t *testing.T, audience, scope string) owneradmission.Request {
	t.Helper()
	return owneradmission.Request{ServiceCredential: credential, Delegation: token(t, func(c jwt.MapClaims) {
		c["aud"], c["scope"] = audience, scope
	})}
}

func TestValidateImportUsesItsOwnProfileAndTakesOwnerAndRevisionFromTheDecision(t *testing.T) {
	f := newValidateFixture(t)
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	view, err := gate.ValidateImportInput(context.Background(), validateToken(t, authority.ImportAudience, authority.ImportValidateScope), f.decode)
	if err != nil || view.Status != "VALIDATING" || f.checks != 1 || f.decodes != 1 || len(f.runs) != 1 {
		t.Fatalf("authorized validation did not run once: %+v, %v", view, err)
	}
	want := importvalidate.Command{OwnerID: 9007199254740993, MemberRevision: 7, SessionID: 55, Key: "validate-key", Target: `{"a":"b"}`}
	if f.runs[0] != want {
		t.Fatalf("the command must carry the verified owner and revision: %+v", f.runs[0])
	}
}

func TestValidateImportIgnoresAnOwnerSetByTheDecoder(t *testing.T) {
	f := newValidateFixture(t)
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	forged := func() (importvalidate.Command, error) {
		return importvalidate.Command{OwnerID: 1, MemberRevision: 99, SessionID: 55, Key: "validate-key"}, nil
	}
	if _, err := gate.ValidateImportInput(context.Background(), validateToken(t, authority.ImportAudience, authority.ImportValidateScope), forged); err != nil {
		t.Fatal(err)
	}
	if f.runs[0].OwnerID != 9007199254740993 || f.runs[0].MemberRevision != 7 {
		t.Fatalf("a decoded owner or revision replaced the verified decision: %+v", f.runs[0])
	}
}

func TestValidateImportRejectsOtherScopesBeforeAuthority(t *testing.T) {
	for _, tc := range []struct {
		name, audience, scope string
		want                  error
	}{
		{"create", authority.ImportAudience, authority.ImportCreateScope, owneradmission.ErrDelegation},
		{"upload", authority.ImportAudience, authority.ImportArtifactUploadScope, owneradmission.ErrDelegation},
		{"raw delete", authority.ImportAudience, authority.ImportArtifactDeleteScope, owneradmission.ErrDelegation},
		{"session read", authority.ImportAudience, authority.ImportSessionGetScope, owneradmission.ErrDelegation},
		{"account-book audience", authority.AccountBookWriteAudience, authority.ImportValidateScope, owneradmission.ErrDelegation},
		{"metadata", authority.Audience, authority.Scope, owneradmission.ErrDelegation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newValidateFixture(t)
			gate, err := delegation.New(f.options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(gate.Close)

			_, err = gate.ValidateImportInput(context.Background(), validateToken(t, tc.audience, tc.scope), f.decode)
			if !errors.Is(err, tc.want) || f.checks != 0 || f.decodes != 0 || len(f.runs) != 0 {
				t.Fatalf("scope %q reached authority or the validation: %v", tc.scope, err)
			}
		})
	}
}

func TestValidateScopeDoesNotOpenOtherImportOperations(t *testing.T) {
	f := newValidateFixture(t)
	calls := 0
	f.options.CreateImport = func(context.Context, importcreate.Command, int64) (importsession.SessionView, error) {
		calls++
		return importsession.SessionView{}, nil
	}
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	request := validateToken(t, authority.ImportAudience, authority.ImportValidateScope)
	if _, err := gate.CreateImportInput(context.Background(), request, func() (importcreate.Command, error) { return importcreate.Command{}, nil }); err == nil || calls != 0 {
		t.Fatalf("a validate delegation created an Import: %v", err)
	}
}

func TestValidateImportRequiresItsOwnCallerPermission(t *testing.T) {
	f := newValidateFixture(t)
	f.options.Callers[0].ValidateImportAllowed = false
	f.options.Callers[0].ReadAllowed = true
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	_, err = gate.ValidateImportInput(context.Background(), validateToken(t, authority.ImportAudience, authority.ImportValidateScope), f.decode)
	if !errors.Is(err, owneradmission.ErrForbidden) || f.checks != 0 || len(f.runs) != 0 {
		t.Fatalf("another permission opened validation: %v", err)
	}
}

func TestValidateImportPermissionNeedsCapabilityAndCoreCaller(t *testing.T) {
	f := newValidateFixture(t)
	f.options.Callers[0].ID = "gateway"
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("an unsupported caller received validation: %v", err)
	}

	f = newValidateFixture(t)
	f.options.ValidateImport = nil
	f.options.GetImportSession = func(context.Context, importsession.Query) (importsession.SessionView, error) {
		return importsession.SessionView{}, nil
	}
	if _, err := delegation.New(f.options); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatalf("a permission without its capability was accepted: %v", err)
	}
}

func TestValidateImportKeepsUnknownOutcomeAfterDeadline(t *testing.T) {
	f := newValidateFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	f.options.ValidateImport = func(context.Context, importvalidate.Command) (importsession.SessionView, error) {
		cancel()
		return importsession.SessionView{}, importvalidate.ErrOutcomeUnknown
	}
	gate, err := delegation.New(f.options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gate.Close)

	_, err = gate.ValidateImportInput(ctx, validateToken(t, authority.ImportAudience, authority.ImportValidateScope), f.decode)
	if !errors.Is(err, importvalidate.ErrOutcomeUnknown) {
		t.Fatalf("a lost commit answer was replaced by the cancellation: %v", err)
	}
}
