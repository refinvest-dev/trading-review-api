// Package revisionfiles lets another module keep copies derived from a published Revision under the
// deletion rules of the Revision's files. Record owns those rules: a deletion marks the Revision first and
// removes files only while no writer holds it.
package revisionfiles

import (
	"context"
	"errors"
	"io"
)

var (
	// ErrDeleted is a Revision whose file deletion has started. Nothing may be written for it again.
	ErrDeleted     = errors.New("revision files are being deleted")
	ErrUnavailable = errors.New("revision file guard unavailable")
)

// Lease is held while a copy of one Revision is written.
type Lease interface {
	// Check fails with ErrDeleted once the deletion has marked the Revision. A writer calls it before it
	// publishes what it wrote and removes its own files when it fails.
	Check() error
	Close() error
}

type Guard struct {
	// Write keeps a deletion of the Revision's files waiting until the lease is closed.
	Write func(ctx context.Context, revisionID string) (Lease, error)
	// WhenIdle runs clean while no writer holds the Revision. ran is false when one does.
	WhenIdle func(ctx context.Context, revisionID string, clean func() error) (ran bool, err error)
}

// Spool is a private copy on disk, encrypted with a key kept only in memory. It counts as a writer: a deletion of
// the Revision's files waits until it is closed.
type Spool interface {
	io.Writer
	// Reader returns the written bytes from the start. The caller closes it before Close and checks the hash of
	// what it read.
	Reader() (io.ReadCloser, error)
	// Close removes the copy.
	Close() error
}

// CreateSpool fails with ErrDeleted once the deletion has marked the Revision. A copy that a stopped process left
// is unreadable, and the sweep of result spools removes it.
type CreateSpool func(ctx context.Context, revisionID string) (Spool, error)
