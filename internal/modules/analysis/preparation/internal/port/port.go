// Package port is what the preparation of analysis inputs needs from the database and from file storage.
package port

import (
	"context"
	"errors"
	"time"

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
}

// Store is bound to one transaction.
type Store interface {
	// Now is the database clock at the time of the call, not the start of the transaction.
	Now(ctx context.Context) (time.Time, error)
	// LoadRun reads without a lock; found is false when the Run is gone.
	LoadRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	LockRun(ctx context.Context, runID int64) (run domain.Run, found bool, err error)
	// DispatchPending is true while nothing has taken the Run past its queue entry.
	DispatchPending(ctx context.Context, runID int64) (bool, error)
	LoadBinding(ctx context.Context, runID int64) (binding Binding, found bool, err error)
	// ListFiles returns the stored files of the Revision, at most one of each role.
	ListFiles(ctx context.Context, revisionID string) ([]File, error)
	// InsertFile keeps an existing row of the same Revision and role.
	InsertFile(ctx context.Context, file File, at time.Time) error
	// InsertBinding reports false when the Run already has one.
	InsertBinding(ctx context.Context, binding Binding, at time.Time) (bool, error)
	// UpdateRun stores the version and update time of a Run whose version was the previous one.
	UpdateRun(ctx context.Context, run domain.Run) error
}

// Tx runs one transaction with the store and the Record source lock of it.
type Tx func(context.Context, func(context.Context, Store, record.LockSource) error) error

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
