// Package analysisadmission is what Analysis learns about a published Revision inside the
// transaction that admits a Run of it (ADR-102). It is an in-process capability bound to that
// transaction, not an HTTP contract or proof of authentication.
package analysisadmission

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNotFound covers a Revision that is absent or owned by someone else.
	ErrNotFound = errors.New("analysis source not found")
	// ErrDeleted is an owned Revision whose ImportSession, Book or Account is being deleted, is
	// deleted or is inactive.
	ErrDeleted   = errors.New("analysis source is deleted or inactive")
	ErrIntegrity = errors.New("stored analysis source is inconsistent")
)

// Source is the facts of one published Revision and of its live parents.
type Source struct {
	// RevisionID is the stored spelling, which every identity of the Run uses.
	RevisionID                string
	BookID                    int64
	SessionID                 int64
	SessionDeletionGeneration int64
	BookDeletionGeneration    int64
	LedgerContentHash         string
	ManifestHash              string
	QualityStatus             string
	// InputAvailable is true when the Revision is a V2 result pair with every engine input of its
	// Review Units. A Revision without Review Units needs none.
	InputAvailable bool
}

// LockSource locks the Account, Book and ImportSession of the owner's Revision in the order the
// deletion writers use and reads the Revision under those locks. They are held until the
// transaction ends. Only the original files being deleted or expired does not block it.
type LockSource func(ctx context.Context, ownerID int64, revisionID string) (Source, error)

// Period is a half open range of time.
type Period struct{ StartInclusive, EndExclusive time.Time }

// CountTrades is how many Review Units of a Revision opened or closed in the period. A unit that did both counts once.
// The transaction has to hold the locks that LockSource takes.
type CountTrades func(ctx context.Context, revisionID string, period Period) (int64, error)

// Latest is what a Book points to. An empty RevisionID and a zero RunID are none.
type Latest struct {
	RevisionID string
	RunID      int64
}

// LatestAnalysis reads and moves the latest analysis pointer of a Book. The transaction has to hold the Book lock
// that LockSource takes. Record keeps the pointer; which Run it names is decided by Analysis, which owns the Runs.
type LatestAnalysis interface {
	Latest(ctx context.Context, ownerID, bookID int64) (Latest, error)
	// MoveLatest names runID instead of what Latest returned. It returns ErrIntegrity when the Book no longer
	// points there.
	MoveLatest(ctx context.Context, ownerID, bookID int64, from Latest, runID int64) error
}
