package contract

import (
	"context"
	"errors"
)

var (
	ErrInputUnavailable = errors.New("input artifact unavailable or changed")
	ErrLeaseLost        = errors.New("dispatch lease lost")
	ErrActiveRun        = errors.New("session already has an active fixture run")
	ErrTicketMismatch   = errors.New("ticket does not match immutable run input")
)

// Input contains only fixture identities/pins, not a Compute wire or hash schema.
// Arrays are copied by value; artifact order is preserved in stored input.
type ArtifactPin struct {
	ID         string
	Generation int64
}

type Input struct {
	Target                            Target
	Session                           string
	BookGeneration, SessionGeneration int64
	Artifacts                         [2]ArtifactPin
}

type Ticket struct {
	Run, Owner string
	Attempt    int64
	Input      Input
}

type Importing interface {
	CreateSession(context.Context, Input) error
	Admit(context.Context, Input, string) error
	Grant(context.Context, Input, string) error
	DeleteArtifact(context.Context, Input, string) error
	InvalidateSession(context.Context, Input) error
}

type Dispatch interface {
	Claim(context.Context, string) (Ticket, bool, error)
}

type Execution interface {
	Finish(context.Context, Ticket) error
}

type Inventory interface {
	SnapshotDeletion(context.Context, Target, string) error
}
