// Package contract is the fixture's business-only module boundary.
package contract

import (
	"context"
	"errors"
)

var (
	ErrDenied     = errors.New("owner or parent mismatch")
	ErrBlocked    = errors.New("scope blocked")
	ErrStale      = errors.New("generation mismatch")
	ErrNoDeletion = errors.New("matching deletion request required")
)

type Target struct {
	Actor   string
	Account string
	Book    string
}

type Access interface {
	RequireRevision(context.Context, Target, int64, string) error
}

type Control interface {
	RequireDeletion(context.Context, Target, string) error
}

type Publication interface {
	Publish(context.Context, Target, int64, string) error
}

type Deletion interface {
	Begin(context.Context, Target, string) error
	Seal(context.Context, Target, string, int64) error
}

type Raw interface {
	DeleteRaw(context.Context, Target, int64) error
}
