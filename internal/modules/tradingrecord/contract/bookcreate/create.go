// Package bookcreate defines an in-process command, not an HTTP or authentication profile.
package bookcreate

import (
	"errors"
	"time"
)

type Command struct {
	// Identity must come from a verified caller; these strings are not authority proofs.
	OwnerID         string
	AccountID       string
	DisplayName     string
	ProductFamily   string
	PositionMode    string
	SettlementAsset string
	ReviewTimezone  string
	Key             string
}

// Result contains current metadata. DisplayName is internal data, not a new public wire field.
type Result struct {
	ID              string
	AccountID       string
	Venue           string
	DisplayName     string
	ProductFamily   string
	PositionMode    string
	SettlementAsset string
	ReviewTimezone  string
	Status          string
	CreatedAt       time.Time
}

var (
	ErrInvalidArgument      = errors.New("invalid book creation input")
	ErrInvalidTimezone      = errors.New("invalid book review timezone")
	ErrNotFound             = errors.New("book creation parent not found")
	ErrDeleted              = errors.New("book creation scope unavailable")
	ErrConflict             = errors.New("book creation key payload conflict")
	ErrIntegrity            = errors.New("book creation state inconsistent")
	ErrUnavailable          = errors.New("book creation unavailable")
	ErrAuthorityDenied      = errors.New("book creation member authority denied")
	ErrAuthorityUnavailable = errors.New("book creation member authority unavailable")
	ErrOutcomeUnknown       = errors.New("book creation commit outcome unknown")
)
