package owneradmission

import "time"

// AuthorityStage is a fixed name for how far a Core authority check went before it failed.
type AuthorityStage string

const (
	AuthorityPrepare  AuthorityStage = "prepare"  // nothing was sent: the credential or the request was not usable
	AuthorityConnect  AuthorityStage = "connect"  // no connection: name lookup, a free connection or the TCP dial
	AuthorityTLS      AuthorityStage = "tls"      // the handshake, including the trust in the certificate
	AuthorityResponse AuthorityStage = "response" // connected, but the reply did not arrive or did not end
	AuthorityStatus   AuthorityStage = "status"   // a status other than 200
	AuthorityFormat   AuthorityStage = "format"   // a 200 whose headers or body are not the reply to this check
)

// AuthorityFailure describes an authority check without a decision. It holds no error, address, token,
// credential or Member, so its owner can log every field.
type AuthorityFailure struct {
	Stage       AuthorityStage
	OSErrorCode uint64 // zero when the operating system reported none
	HTTPStatus  int    // zero when no response arrived
	Elapsed     time.Duration
}
