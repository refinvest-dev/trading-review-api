// Package admission is the in-process contract of runTradingAnalysis (ADR-102). It is not an HTTP
// contract or proof of authentication, and no route or Worker is installed with it.
package admission

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrInvalidArgument is a malformed request, including an analysisConfig that does not follow the schema.
	ErrInvalidArgument = errors.New("invalid analysis request")
	ErrInvalidKey      = errors.New("invalid analysis idempotency key")
	// ErrInvalidConfig is an analysisConfig that follows the schema and states a value that cannot be used.
	ErrInvalidConfig      = errors.New("invalid requested analysis config")
	ErrVersionUnavailable = errors.New("analytics version set is not approved")
	// ErrInputUnavailable is a Revision published without the complete V2 engine inputs.
	ErrInputUnavailable = errors.New("revision has no analytics input")
	// ErrNotFound covers a Revision that is absent or owned by someone else.
	ErrNotFound = errors.New("revision not found")
	// ErrDeleted is an owned Revision, or one of its parents, that is deleted or inactive.
	ErrDeleted         = errors.New("revision is deleted or inactive")
	ErrPayloadConflict = errors.New("idempotency key was used with another request")
	// ErrStateConflict is a logical execution that exists with another publishAsLatest intent.
	ErrStateConflict = errors.New("analysis exists with another publication intent")
	// ErrConcurrent is a transaction that was rolled back; the same key can be sent again.
	ErrConcurrent           = errors.New("concurrent analysis admission")
	ErrAuthorityDenied      = errors.New("member access denied")
	ErrAuthorityUnavailable = errors.New("member authority unavailable")
	ErrIntegrity            = errors.New("stored analysis is inconsistent")
	ErrUnavailable          = errors.New("analysis admission unavailable")
	// ErrOutcomeUnknown is a commit whose result is not known. The same key and input recover it.
	ErrOutcomeUnknown = errors.New("analysis admission outcome unknown")
)

// TooManyTrades refuses a new Run whose period has more trades than the deployment analyzes (ADR-107).
type TooManyTrades struct{ Count, Limit int64 }

func (e TooManyTrades) Error() string {
	return fmt.Sprintf("the analysis period has %d trades, over the limit of %d", e.Count, e.Limit)
}

// Command is a request of a caller whose identity was verified. OwnerID is not a proof of it.
type Command struct {
	OwnerID int64
	// MemberRevision is the authority revision the Member row is rechecked against in the Tx.
	MemberRevision int64
	RevisionID     string
	Key            string
	// VersionSet is the analyticsVersionSet object; empty when it was omitted or null.
	VersionSet []byte
	// AnalysisConfig is the analysisConfig object. Only timezoneDatabaseVersion may be left out.
	AnalysisConfig []byte
	// PublishAsLatest is nil when it was omitted, which means true.
	PublishAsLatest *bool
}

// Run is the current state of an admitted or existing Run.
type Run struct {
	ID            int64
	BookID        int64
	RevisionID    string
	Status        string
	ProgressStage string
	// VersionSet and AnalysisConfig are the canonical JSON pinned at admission.
	VersionSet         []byte
	AnalysisConfig     []byte
	AnalysisConfigHash string
	QualityStatus      string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	CompletedAt        *time.Time
	Failure            *Failure
	// Result is set exactly when the Run is COMPLETED.
	Result *Result
}

// Result names the published result of a COMPLETED Run.
type Result struct {
	ID           int64
	ResultHash   string
	EvidenceHash string
}

type Failure struct {
	Code      string
	Retryable bool
}

// Admit admits a Run or returns the one the request names.
type Admit func(context.Context, Command) (Run, error)
