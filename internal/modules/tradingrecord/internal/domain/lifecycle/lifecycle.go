// Package lifecycle owns the status and deletion generation rule that Account and Book share.
// ImportSession and artifact states have their own meanings and do not use it.
package lifecycle

import "errors"

type Status string

const (
	Active          Status = "ACTIVE"
	Archived        Status = "ARCHIVED"
	DeletionPending Status = "DELETION_PENDING"
	DeletionFailed  Status = "DELETION_FAILED"
)

var (
	ErrNotOwned     = errors.New("owner mismatch")
	ErrDeleted      = errors.New("scope deleted")
	ErrInvalidState = errors.New("invalid persisted scope")
	ErrNotActive    = errors.New("account or book is not active")
	ErrInvalidTime  = errors.New("invalid metadata time")
)

// Validate checks that the deletion generation matches the status.
func Validate(status Status, generation int64) error {
	if generation < 0 {
		return ErrInvalidState
	}

	switch status {
	case Active, Archived:
		if generation != 0 {
			return ErrInvalidState
		}
	case DeletionPending, DeletionFailed:
		if generation == 0 {
			return ErrInvalidState
		}
	default:
		return ErrInvalidState
	}

	return nil
}
