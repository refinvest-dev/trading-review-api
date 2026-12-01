// Package importsession defines the in-process ImportSession read contract.
package importsession

import (
	"context"
	"errors"
)

type Query struct {
	// OwnerID must come from a caller that has checked current Member authority.
	OwnerID   string
	SessionID string
}

type Get func(context.Context, Query) (SessionView, error)

var (
	ErrInvalidArgument = errors.New("invalid import session query input")
	ErrNotFound        = errors.New("import session scope not found")
	ErrDeleted         = errors.New("import session scope unavailable")
	ErrIntegrity       = errors.New("import session state inconsistent")
	ErrUnavailable     = errors.New("import session query unavailable")
)
