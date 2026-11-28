package authority

// Profile is selected by the server's operation. Its zero value is invalid.
type Profile uint8

const (
	MetadataProfile Profile = iota + 1
	AccountListProfile
)

const AccountListScope = "trading-review:owner:accounts:list"

func (p Profile) Valid() bool {
	return p == MetadataProfile || p == AccountListProfile
}

func (p Profile) Audience() string {
	if !p.Valid() {
		return ""
	}
	return Audience
}

func (p Profile) Scope() string {
	switch p {
	case MetadataProfile:
		return Scope
	case AccountListProfile:
		return AccountListScope
	default:
		return ""
	}
}
