package delegation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func listToken(t *testing.T) string {
	t.Helper()
	return token(t, func(c jwt.MapClaims) { c["scope"] = authority.AccountListScope })
}

func TestAccountListPermissionAndProfileAreIndependent(t *testing.T) {
	for _, test := range []struct {
		name                 string
		read, list, metadata bool
		want                 error
	}{
		{"read does not grant list", true, false, false, owneradmission.ErrForbidden},
		{"list without read", false, true, false, nil},
		{"list does not grant metadata", false, true, true, owneradmission.ErrForbidden},
		{"read still grants metadata", true, false, true, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls, checks := 0, 0
			o := options(t, &calls)
			o.Callers[0].ReadAllowed = test.read
			o.Callers[0].ListAccountsAllowed = test.list
			profile := authority.AccountListProfile
			if test.metadata {
				profile = authority.MetadataProfile
			}

			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				checks++
				if e.Profile != profile {
					t.Error("authority lost validated route profile")
				}
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			}
			o.ListAccounts = func(_ context.Context, q ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
				calls++
				if q.OwnerID != "9007199254740993" || q.Page != 2147483647 || q.Size != 100 {
					t.Error("unverified owner override or paging loss")
				}
				return ownerquery.AccountPage{Page: q.Page, Size: q.Size}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()

			req := owneradmission.Request{ServiceCredential: credential, Delegation: listToken(t), ResourceID: "foreign-owner"}
			if test.metadata {
				req.Delegation = token(t, nil)
				_, err = gate.Account(context.Background(), req)
			} else {
				_, err = gate.ListAccounts(context.Background(), req, owneradmission.AccountListQuery{Page: 2147483647, Size: 100})
			}
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			wantCalls := 0
			if test.want == nil {
				wantCalls = 1
			}
			if calls != wantCalls || checks != wantCalls {
				t.Fatal("denied request reached authority/consumer or authority repeated")
			}
		})
	}
}

func TestAccountListRejectsWrongProfileBeforeAuthority(t *testing.T) {
	for name, change := range map[string]func(jwt.MapClaims){
		"metadata scope":        func(c jwt.MapClaims) { c["scope"] = authority.Scope },
		"scope array":           func(c jwt.MapClaims) { c["scope"] = []string{authority.AccountListScope} },
		"multiple scopes":       func(c jwt.MapClaims) { c["scope"] = authority.Scope + " " + authority.AccountListScope },
		"old proposed audience": func(c jwt.MapClaims) { c["aud"] = "refinvest:trading-review:account-list:v1" },
		"wrong actor":           func(c jwt.MapClaims) { c["act"] = map[string]string{"sub": "gateway"} },
	} {
		t.Run(name, func(t *testing.T) {
			calls, checks := 0, 0
			o := options(t, &calls)
			o.Callers[0].ListAccountsAllowed = true
			o.ListAccounts = func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
				calls++
				return ownerquery.AccountPage{}, nil
			}
			o.Check = func(context.Context, authority.Expected) (authority.Decision, error) {
				checks++
				return authority.Decision{}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()
			signed := token(t, func(c jwt.MapClaims) { c["scope"] = authority.AccountListScope; change(c) })
			_, err = gate.ListAccounts(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: signed}, owneradmission.AccountListQuery{Size: 20})
			if !errors.Is(err, owneradmission.ErrDelegation) || calls != 0 || checks != 0 {
				t.Fatal("wrong profile crossed admission")
			}
		})
	}
	calls := 0
	gate, err := delegation.New(options(t, &calls))
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	_, err = gate.Account(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: listToken(t), ResourceID: "1"})
	if !errors.Is(err, owneradmission.ErrDelegation) || calls != 0 {
		t.Fatal("list scope admitted to metadata")
	}
}

func TestAccountListAuthorityInputAndConsumerFailures(t *testing.T) {
	for _, kind := range []string{"member denied", "authority unavailable", "identity mismatch", "bad revision", "cancel", "page", "size", "not found", "deleted", "deadline", "closed"} {
		t.Run(kind, func(t *testing.T) {
			calls, checks := 0, 0
			o := options(t, &calls)
			o.Account, o.Book = nil, nil
			o.Callers[0].ReadAllowed, o.Callers[0].ListAccountsAllowed = false, true
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := owneradmission.ErrAuthorityUnavailable
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				checks++
				d := authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}
				switch kind {
				case "member denied":
					return authority.Decision{}, owneradmission.ErrMemberDenied
				case "authority unavailable":
					return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
				case "identity mismatch":
					d.MemberID = "2"
				case "bad revision":
					d.PolicyRevision = "01"
				case "cancel":
					cancel()
				}
				return d, nil
			}
			o.ListAccounts = func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
				calls++
				err := ownerquery.ErrNotFound
				if kind == "deleted" {
					err = ownerquery.ErrDeleted
				}
				if kind == "deadline" {
					err = context.DeadlineExceeded
				}
				return ownerquery.AccountPage{Total: 99}, err
			}
			input := owneradmission.AccountListQuery{Size: 20}
			switch kind {
			case "member denied":
				want = owneradmission.ErrMemberDenied
			case "cancel":
				want = context.Canceled
			case "page":
				input.Page = 2147483648
				want = ownerquery.ErrInvalidArgument
			case "size":
				input.Size = 0
				want = ownerquery.ErrInvalidArgument
			case "not found", "deleted":
				want = ownerquery.ErrUnavailable
			case "deadline":
				want = context.DeadlineExceeded
			case "closed":
				want = owneradmission.ErrUnavailable
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()
			if kind == "closed" {
				gate.Close()
			}
			result, err := gate.ListAccounts(ctx, owneradmission.Request{ServiceCredential: credential, Delegation: listToken(t)}, input)
			wantCalls := 0
			if kind == "not found" || kind == "deleted" || kind == "deadline" {
				wantCalls = 1
			}
			wantChecks := 1
			if kind == "closed" {
				wantChecks = 0
			}
			if !errors.Is(err, want) || calls != wantCalls || checks != wantChecks || result.Total != 0 || len(result.Items) != 0 {
				t.Fatalf("failure leaked result or crossed boundary: %v calls=%d checks=%d", err, calls, checks)
			}
		})
	}
}

func TestAccountListRequiresConsumerForPermission(t *testing.T) {
	calls := 0
	o := options(t, &calls)
	o.Callers[0].ListAccountsAllowed = true
	if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("list permission silently enabled without consumer")
	}
}
