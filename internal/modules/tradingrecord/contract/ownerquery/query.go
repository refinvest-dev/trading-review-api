// Package ownerquery defines in-process owner query capabilities, not an HTTP or authentication contract.
package ownerquery

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidArgument = errors.New("invalid owner query")
	ErrNotFound        = errors.New("resource not found")
	ErrDeleted         = errors.New("resource deleted")
	ErrUnavailable     = errors.New("owner query unavailable")
)

// Request must be built from a verified caller identity. OwnerID is never an authentication proof.
// The current database profile uses canonical positive decimal int64 IDs.
type Request struct{ OwnerID, ResourceID string }

// Account and Book are value projections. They expose no domain, SQL or transaction types.
type Account struct {
	ID          string
	Venue       string
	DisplayName string
	Status      string
	CreatedAt   time.Time
}

type Book struct {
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

// Queries is a transaction-bound read capability without commit or mutation authority.
type Queries interface {
	Account(context.Context, Request) (Account, error)
	Book(context.Context, Request) (Book, error)
}
