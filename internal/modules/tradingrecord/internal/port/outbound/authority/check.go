package authority

import "context"

const Audience = "refinvest:trading-review:owner-query:v1"
const Scope = "trading-review:owner:read"

// Expected is produced by the ingress verifier. Exported fields alone are not an authentication proof.
type Expected struct {
	Profile                            Profile
	Token, Subject, Actor, Issuer, JTI string
	IssuedAt, NotBefore, ExpiresAt     int64
}

func (Expected) String() string     { return "AuthorityExpected(redacted)" }
func (e Expected) GoString() string { return e.String() }

type Decision struct{ MemberID, PolicyRevision string }

type Check func(context.Context, Expected) (Decision, error)
