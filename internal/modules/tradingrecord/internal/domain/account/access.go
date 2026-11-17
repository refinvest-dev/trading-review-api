// Package account owns Account identity and the read access policy used by the first query slice.
package account

import "errors"

type ID int64

type OwnerID int64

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
	ErrArchived     = errors.New("archived parent or book access is not enabled")
)

// Scope is a value snapshot, not a reusable authorization token or a complete write Aggregate.
type Scope struct {
	ID         ID
	Owner      OwnerID
	Venue      string
	Status     Status
	Generation int64
}

func ValidateLifecycle(status Status, generation int64) error {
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

func (s Scope) RequireRead(owner OwnerID) error {
	if owner <= 0 || s.Owner != owner {
		return ErrNotOwned
	}
	if s.ID <= 0 || s.Venue != "BINANCE" {
		return ErrInvalidState
	}

	if err := ValidateLifecycle(s.Status, s.Generation); err != nil {
		return err
	}

	if s.Status == DeletionPending || s.Status == DeletionFailed {
		return ErrDeleted
	}

	return nil
}
