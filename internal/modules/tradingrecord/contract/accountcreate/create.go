// Package accountcreate defines an in-process command, not an HTTP/authentication contract.
package accountcreate

import (
	"errors"
	"time"
)

var (
	ErrInvalidArgument      = errors.New("invalid account creation input")
	ErrConflict             = errors.New("account creation key payload conflict")
	ErrDeleted              = errors.New("account creation result deleted")
	ErrIntegrity            = errors.New("account creation state inconsistent")
	ErrUnavailable          = errors.New("account creation unavailable")
	ErrAuthorityDenied      = errors.New("account creation member authority denied")
	ErrAuthorityUnavailable = errors.New("account creation member authority unavailable")
	ErrOutcomeUnknown       = errors.New("account creation commit outcome unknown")
)

// Command.OwnerID must come from a verified caller. A numeric string is not authority.
type Command struct {
	OwnerID     string
	Venue       string
	DisplayName string
	Key         string
}

// Result is current allowed metadata, not a frozen admission receipt or a domain snapshot.
type Result struct {
	ID          string
	Venue       string
	DisplayName string
	Status      string
	CreatedAt   time.Time
}
