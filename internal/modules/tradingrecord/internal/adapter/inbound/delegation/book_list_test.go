package delegation_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/ownerquery"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/delegation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/authority"
)

func bookToken(t *testing.T) string {
	t.Helper()
	return token(t, func(c jwt.MapClaims) { c["scope"] = authority.BookListScope })
}

func TestBookListThreeProfilesNeverGrantEachOther(t *testing.T) {
	profiles := []authority.Profile{authority.MetadataProfile, authority.AccountListProfile, authority.BookListProfile}
	for _, target := range profiles {
		for _, presented := range profiles {
			t.Run(target.Scope()+"/"+presented.Scope(), func(t *testing.T) {
				calls, checks := 0, 0
				o := options(t, &calls)
				o.Callers[0].ListAccountsAllowed = true
				o.Callers[0].ListBooksAllowed = true
				o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
					checks++
					if e.Profile != target {
						t.Error("wrong authority profile")
					}
					return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
				}
				o.ListAccounts = func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
					calls++
					return ownerquery.AccountPage{}, nil
				}
				o.ListBooks = func(_ context.Context, q ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
					calls++
					if q.OwnerID != "9007199254740993" || q.AccountID != "1" || q.Page != 2147483647 || q.Size != 100 {
						t.Error("identity/page binding changed")
					}
					return ownerquery.BookPage{Page: q.Page, Size: q.Size}, nil
				}
				gate, err := delegation.New(o)
				if err != nil {
					t.Fatal(err)
				}
				defer gate.Close()

				signed := token(t, func(c jwt.MapClaims) { c["scope"] = presented.Scope() })
				request := owneradmission.Request{ServiceCredential: credential, Delegation: signed, ResourceID: "foreign-owner"}
				switch target {
				case authority.MetadataProfile:
					_, err = gate.Book(context.Background(), request)
				case authority.AccountListProfile:
					_, err = gate.ListAccounts(context.Background(), request, owneradmission.AccountListQuery{Size: 20})
				case authority.BookListProfile:
					_, err = gate.ListBooks(context.Background(), request, owneradmission.BookListQuery{AccountID: "1", Page: 2147483647, Size: 100})
				}
				if target == presented {
					if err != nil || checks != 1 || calls != 1 {
						t.Fatal("exact profile denied", err)
					}
				} else if !errors.Is(err, owneradmission.ErrDelegation) || checks != 0 || calls != 0 {
					t.Fatal("cross-profile request reached authority or resource")
				}
			})
		}
	}
}

func TestBookListCallerPermissionIsIndependentAndDefaultDeny(t *testing.T) {
	for _, test := range []struct {
		name                  string
		read, accounts, books bool
		want                  error
	}{
		{"metadata does not grant Books", true, false, false, owneradmission.ErrForbidden},
		{"Accounts does not grant Books", false, true, false, owneradmission.ErrForbidden},
		{"Books without metadata or Accounts", false, false, true, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls, checks := 0, 0
			o := options(t, &calls)
			o.Callers[0].ReadAllowed = test.read
			o.Callers[0].ListAccountsAllowed = test.accounts
			o.Callers[0].ListBooksAllowed = test.books
			o.ListAccounts = func(context.Context, ownerquery.ListAccountsQuery) (ownerquery.AccountPage, error) {
				return ownerquery.AccountPage{}, nil
			}
			o.ListBooks = func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
				calls++
				return ownerquery.BookPage{}, nil
			}
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				checks++
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()
			_, err = gate.ListBooks(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: bookToken(t)}, owneradmission.BookListQuery{AccountID: "1", Size: 20})
			if !errors.Is(err, test.want) {
				t.Fatal("unexpected permission result", err)
			}
			if test.want != nil && (calls != 0 || checks != 0) {
				t.Fatal("caller deny reached authority/resource")
			}
		})
	}
	calls := 0
	o := options(t, &calls)
	o.Callers[0].ListBooksAllowed = true
	if _, err := delegation.New(o); !errors.Is(err, owneradmission.ErrConfig) {
		t.Fatal("Book permission accepted without consumer")
	}
}

func TestBookListRejectsMalformedTokensBeforeAuthorityAndDecode(t *testing.T) {
	for name, change := range map[string]func(jwt.MapClaims){
		"scope array":     func(c jwt.MapClaims) { c["scope"] = []string{authority.BookListScope} },
		"multiple scopes": func(c jwt.MapClaims) { c["scope"] = authority.Scope + " " + authority.BookListScope },
		"wildcard":        func(c jwt.MapClaims) { c["scope"] = "trading-review:owner:*" },
		"wrong audience":  func(c jwt.MapClaims) { c["aud"] = "refinvest:trading-review:book-list:v1" },
		"wrong actor":     func(c jwt.MapClaims) { c["act"] = map[string]string{"sub": "gateway"} },
		"numeric owner":   func(c jwt.MapClaims) { c["sub"] = 9007199254740993 },
	} {
		t.Run(name, func(t *testing.T) {
			calls, checks, decoded := 0, 0, 0
			o := options(t, &calls)
			o.Callers[0].ListBooksAllowed = true
			o.ListBooks = func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
				calls++
				return ownerquery.BookPage{}, nil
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
			signed := token(t, func(c jwt.MapClaims) { c["scope"] = authority.BookListScope; change(c) })
			_, err = gate.ListBooksInput(context.Background(), owneradmission.Request{ServiceCredential: credential, Delegation: signed}, func() (owneradmission.BookListQuery, error) {
				decoded++
				return owneradmission.BookListQuery{AccountID: "1", Size: 20}, nil
			})
			if !errors.Is(err, owneradmission.ErrDelegation) || calls != 0 || checks != 0 || decoded != 0 {
				t.Fatal("malformed profile crossed admission")
			}
		})
	}
}

func TestBookListFreshAuthorityAndFailuresDoNotReturnStaleData(t *testing.T) {
	for _, kind := range []string{"Member denial", "authority unavailable", "identity mismatch", "bad policy revision", "nil decode", "invalid parent", "page overflow", "size zero", "parent absent", "parent deleted", "cancel", "deadline", "closed"} {
		t.Run(kind, func(t *testing.T) {
			calls, checks := 0, 0
			o := options(t, &calls)
			o.Callers[0].ListBooksAllowed = true
			expected := error(nil)
			input := owneradmission.BookListQuery{AccountID: "1", Size: 20}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o.ListBooks = func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
				calls++
				if kind == "parent absent" {
					return ownerquery.BookPage{Total: 10}, ownerquery.ErrNotFound
				}
				if kind == "parent deleted" {
					return ownerquery.BookPage{Total: 10}, ownerquery.ErrDeleted
				}
				return ownerquery.BookPage{Total: 10}, nil
			}
			o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
				checks++
				switch kind {
				case "Member denial":
					return authority.Decision{}, owneradmission.ErrMemberDenied
				case "authority unavailable":
					return authority.Decision{}, owneradmission.ErrAuthorityUnavailable
				case "identity mismatch":
					return authority.Decision{MemberID: "2", PolicyRevision: "1"}, nil
				case "bad policy revision":
					return authority.Decision{MemberID: e.Subject, PolicyRevision: "0"}, nil
				case "cancel":
					cancel()
				case "deadline":
					return authority.Decision{}, context.DeadlineExceeded
				}
				return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
			}
			gate, err := delegation.New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Close()
			switch kind {
			case "Member denial":
				expected = owneradmission.ErrMemberDenied
			case "authority unavailable", "identity mismatch", "bad policy revision":
				expected = owneradmission.ErrAuthorityUnavailable
			case "nil decode":
				expected = ownerquery.ErrUnavailable
			case "invalid parent":
				input.AccountID = "01"
				expected = ownerquery.ErrInvalidArgument
			case "page overflow":
				input.Page = math.MaxInt64
				expected = ownerquery.ErrInvalidArgument
			case "size zero":
				input.Size = 0
				expected = ownerquery.ErrInvalidArgument
			case "parent absent":
				expected = ownerquery.ErrNotFound
			case "parent deleted":
				expected = ownerquery.ErrDeleted
			case "cancel":
				expected = context.Canceled
			case "deadline":
				expected = context.DeadlineExceeded
			case "closed":
				gate.Close()
				expected = owneradmission.ErrUnavailable
			}
			var decode func() (owneradmission.BookListQuery, error)
			if kind != "nil decode" {
				decode = func() (owneradmission.BookListQuery, error) { return input, nil }
			}
			value, err := gate.ListBooksInput(ctx, owneradmission.Request{ServiceCredential: credential, Delegation: bookToken(t)}, decode)
			if !errors.Is(err, expected) || value.Total != 0 || len(value.Items) != 0 {
				t.Fatal("failure exposed stale result", err)
			}
			wantCalls := 0
			if kind == "parent absent" || kind == "parent deleted" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatal("rejected request reached consumer")
			}
			if kind == "closed" && checks != 0 {
				t.Fatal("closed gate called authority")
			}
		})
	}

	calls, checks := 0, 0
	o := options(t, &calls)
	o.Callers[0].ListBooksAllowed = true
	o.ListBooks = func(context.Context, ownerquery.ListBooksQuery) (ownerquery.BookPage, error) {
		calls++
		return ownerquery.BookPage{}, nil
	}
	o.Check = func(_ context.Context, e authority.Expected) (authority.Decision, error) {
		checks++
		if checks == 2 {
			return authority.Decision{}, owneradmission.ErrMemberDenied
		}
		return authority.Decision{MemberID: e.Subject, PolicyRevision: "1"}, nil
	}
	gate, err := delegation.New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	request := owneradmission.Request{ServiceCredential: credential, Delegation: bookToken(t)}
	if _, err = gate.ListBooks(context.Background(), request, owneradmission.BookListQuery{AccountID: "1", Size: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err = gate.ListBooks(context.Background(), request, owneradmission.BookListQuery{AccountID: "1", Size: 20}); !errors.Is(err, owneradmission.ErrMemberDenied) || calls != 1 || checks != 2 {
		t.Fatal("positive authority was cached")
	}
}
