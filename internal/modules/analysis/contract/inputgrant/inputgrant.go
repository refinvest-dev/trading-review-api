// Package inputgrant is the single-read access Compute uses to fetch the two input files of an admitted Run.
// A Worker issues the grants and the API process redeems them.
package inputgrant

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis input grant argument")
	// ErrNotIssuable means the Run, its binding, a parent, the deletion generation or the sent create of the
	// attempt does not allow a grant.
	ErrNotIssuable = errors.New("analysis input grant is not issuable")
	// ErrInputMissing means a bound file is lost or has another size or header. preparation.Restore rebuilds
	// it.
	ErrInputMissing = errors.New("analysis input file is missing")
	// ErrNotFound is the single answer for every refused redemption.
	ErrNotFound    = errors.New("analysis input grant not found")
	ErrUnavailable = errors.New("analysis input grant unavailable")
)

// Lifetime is how long an issued grant can be redeemed. It stays below the five minute Context maximum: Compute
// rejects a grant that expires more than five minutes after its own database clock, so the margin absorbs a clock
// that runs ahead.
const Lifetime = 4*time.Minute + 30*time.Second

// RedemptionPath is the route prefix Compute calls. One token follows it as a single path segment.
const RedemptionPath = "/internal/trading-review/analysis-input-grants/"

// IssueCommand names the Compute attempt the grants belong to.
type IssueCommand struct {
	RunID int64
	// AttemptToken is the opaque token of the attempt, at most 128 bytes. It has to be the one the Run's sent
	// create carries.
	AttemptToken string
	// DeletionGeneration is the Run's execution fence (ADR-105): zero while no deletion blocks the Run.
	DeletionGeneration int64
}

// Grant carries a secret access URI. Callers must not log or persist it.
type Grant struct {
	CoreReferenceID string
	MediaType       string
	ByteSize        int64
	SHA256          string
	AccessURI       string
}

// Grants is one grant for each input file. Both expire together.
type Grants struct {
	LedgerRevisionContent  Grant
	ReconciliationManifest Grant
	ExpiresAt              time.Time
}

// Download is the verified plaintext of one consumed grant. The caller closes Body.
type Download struct {
	Body      io.ReadCloser
	ByteSize  int64
	MediaType string
}

// Issue records two new grants or none. It never ends an earlier grant: a create sent before may still hold it.
type Issue func(context.Context, IssueCommand) (Grants, error)

// Redeem consumes the grant of the token and returns its file.
type Redeem func(context.Context, string) (Download, error)
