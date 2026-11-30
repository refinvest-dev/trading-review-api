package authority

// Profile is selected by the server's operation. Its zero value is invalid.
type Profile uint8

const (
	MetadataProfile Profile = iota + 1
	AccountListProfile
	BookListProfile
	AccountCreateProfile
)

const AccountListScope = "trading-review:owner:accounts:list"
const BookListScope = "trading-review:owner:books:list"
const AccountCreateScope = "trading-review:owner:accounts:create"
const AccountCreateAudience = "refinvest:trading-review:account-book:v1"

func (p Profile) Valid() bool {
	return p == MetadataProfile || p == AccountListProfile || p == BookListProfile || p == AccountCreateProfile
}

func (p Profile) Audience() string {
	if !p.Valid() {
		return ""
	}
	if p == AccountCreateProfile {
		return AccountCreateAudience
	}
	return Audience
}

func (p Profile) Scope() string {
	switch p {
	case MetadataProfile:
		return Scope
	case AccountListProfile:
		return AccountListScope
	case BookListProfile:
		return BookListScope
	case AccountCreateProfile:
		return AccountCreateScope
	default:
		return ""
	}
}
