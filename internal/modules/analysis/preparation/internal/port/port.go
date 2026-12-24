// Package port is what preparing and granting analysis inputs need from the database and from file storage.
package port

import (
	"context"
	"errors"
	"time"

	contract "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/preparation"
	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
	record "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/analysisadmission"
)

// The roles of the two files.
const (
	LedgerRole   = "ledgerRevisionContent"
	ManifestRole = "reconciliationManifest"
)

// ErrConflict is a stored file of the same role with other bytes. It is never overwritten.
var ErrConflict = errors.New("another input file holds this role")

// File is one stored input file of a Revision. ByteSize and SHA256 describe its plaintext.
type File struct {
	RevisionID string
	Role       string
	MediaType  string
	ByteSize   int64
	SHA256     string
	KeyVersion string
	WrappedDEK []byte
}

// Binding is the once-only link of a Run to the two files of its Revision.
type Binding struct {
	RunID               int64
	RevisionID          string
	LedgerReferenceID   string
	ManifestReferenceID string
	InputIdentityJSON   []byte
	AnalysisInputHash   string
	CapabilitySnapshot  []string
	// ClaimEpoch is the Worker claim that wrote the binding; zero without one.
	ClaimEpoch int64
}

// Grant is one single-use read of a bound file. Only the SHA-256 of its token is stored.
type Grant struct {
	TokenHash          string
	RunID              int64
	RevisionID         string
	Role               string
	SHA256             string
	AttemptToken       string
	DeletionGeneration int64
	CreatedAt          time.Time
	ExpiresAt          time.Time
}

// RunReader reads a Run and what is bound to it in one transaction.
type RunReader interface {
	// Now is the database clock at the time of the call, not the start of the transaction.
	Now(ctx context.Context) (time.Time, error)
	// LoadRun reads without a lock; found is false when the Run is gone.
	LoadRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	LockRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	LoadBinding(ctx context.Context, runID int64) (binding Binding, found bool, err error)
	// ListFiles returns the stored files of the Revision, at most one of each role.
	ListFiles(ctx context.Context, revisionID string) ([]File, error)
}

// Store is bound to one transaction.
type Store interface {
	RunReader
	// Claimed locks the Dispatch and is true while the Run still prepares its input under the claim.
	Claimed(ctx context.Context, claim contract.Claim) (bool, error)
	// InsertFile keeps an existing row of the same Revision and role.
	InsertFile(ctx context.Context, file File, at time.Time) error
	// InsertBinding reports false when the Run already has one.
	InsertBinding(ctx context.Context, binding Binding, at time.Time) (bool, error)
	// UpdateRun stores the version and update time of a Run whose version was the previous one.
	UpdateRun(ctx context.Context, run domain.Run) error
}

// Tx runs one transaction with the store and the Record source lock of it.
type Tx func(context.Context, func(context.Context, Store, record.LockSource) error) error

// GrantStore is bound to one transaction that issues or consumes grants.
type GrantStore interface {
	RunReader
	// SentAttempt returns the current attempt token of the Run; sent is false unless a create of the Compute
	// job may have been sent and the Dispatch is not closed.
	SentAttempt(ctx context.Context, runID int64) (token string, sent bool, err error)
	InsertGrant(ctx context.Context, grant Grant) error
	// FindGrantRun reads without a lock which Run an unconsumed grant belongs to.
	FindGrantRun(ctx context.Context, tokenHash string) (runID int64, found bool, err error)
	// ConsumeGrant marks the grant used in one statement and returns its file. It finds nothing unless the
	// grant is unused and unexpired, carries the given deletion generation and the current attempt token of a
	// sent create, and still names the file bound to a PENDING or RUNNING Run. The caller holds the parents
	// of the Run.
	ConsumeGrant(ctx context.Context, tokenHash string, deletionGeneration int64, at time.Time) (
		file File, found bool, err error,
	)
}

// GrantTx runs one transaction with the grant store and the Record source lock of it.
type GrantTx func(context.Context, func(context.Context, GrantStore, record.LockSource) error) error

// StoredFiles reads the input files without writing them.
type StoredFiles interface {
	// Present is true when the file under its final name has the recorded size and format.
	Present(ctx context.Context, file File) (bool, error)
	// Read returns the whole verified plaintext. The caller clears it.
	Read(ctx context.Context, file File) ([]byte, error)
}

// Staged is a file written under a temporary name.
type Staged interface {
	// Publish gives the file its final name.
	Publish(ctx context.Context) error
	// Discard removes the temporary file. It does nothing after Publish.
	Discard()
}

// Files keeps the encrypted input files.
type Files interface {
	// NewKey creates the data key of a new file and returns it wrapped.
	NewKey(ctx context.Context, revisionID, role string) (version string, wrapped []byte, err error)
	// Intact is true when the file under its final name decrypts to the recorded bytes.
	Intact(ctx context.Context, file File) (bool, error)
	// Stage encrypts plaintext with the key of file under a temporary name.
	Stage(ctx context.Context, file File, plaintext []byte) (Staged, error)
	// ListUnfinished calls visit for every Revision that has temporary files.
	ListUnfinished(ctx context.Context, visit func(revisionID string) error) error
	// RemoveTemporaries removes them. The caller knows that no writer holds the Revision.
	RemoveTemporaries(ctx context.Context, revisionID string) (int, error)
}
