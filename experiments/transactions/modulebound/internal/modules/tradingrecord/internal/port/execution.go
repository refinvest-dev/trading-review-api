package port

import (
	"context"

	c "github.com/refinvest-dev/trading-review-api/experiments/transactions/modulebound/internal/modules/tradingrecord/contract"
)

type InputState struct {
	Blocked    bool
	Generation int64
	ActiveRun  string
	Artifacts  [2]ArtifactState
}

type ArtifactState struct {
	Generation int64
	Available  bool
}

type ExecutionStore interface {
	Lock(context.Context, c.Target) (Fence, error)
	LockInputs(context.Context, c.Input) (InputState, error)
	CreateSession(context.Context, c.Input) error
	Admit(context.Context, c.Input, string) error
	Grant(context.Context, c.Input, string) error
	DeleteArtifact(context.Context, c.Input, string) error
	InvalidateSession(context.Context, c.Input) error
	Claim(context.Context, string) (c.Ticket, bool, error)
	LoadInput(context.Context, string) (c.Input, error)
	Finish(context.Context, c.Ticket) error
	SnapshotInputs(context.Context, c.Target, string) error
}
