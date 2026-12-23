// Package analysisaccess is what Analysis learns about the current access to its stored Runs (ADR-102).
// It is an in-process capability bound to the caller's read transaction, not an HTTP contract or proof
// of authentication.
package analysisaccess

import (
	"context"
	"errors"
)

var (
	// ErrNotFound covers a Book that is absent or owned by someone else.
	ErrNotFound = errors.New("analysis book not found")
	// ErrDeleted is an owned Book whose Book or Account is being deleted, is deleted or is inactive.
	ErrDeleted   = errors.New("analysis book is deleted or inactive")
	ErrIntegrity = errors.New("stored analysis parents are inconsistent")
)

// Access reads without locks, so it gives no write authority. The caller's transaction decides what
// snapshot the answers share.
type Access interface {
	CheckBook(ctx context.Context, ownerID, bookID int64) error
	// BlockedSessions are those of the Book's ImportSessions whose analyses a deletion blocks. Deleting
	// only the original files blocks none.
	BlockedSessions(ctx context.Context, ownerID, bookID int64, sessionIDs []int64) ([]int64, error)
}
