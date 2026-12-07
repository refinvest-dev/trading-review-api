package bookdelete

import (
	"context"
	"errors"
	"time"
)

// Lease identifies one claim and the request version observed by that claim.
// Token is an opaque per-claim fence. It must not be logged.
type Lease struct {
	RequestID  int64
	OwnerID    int64
	BookID     int64
	Generation int64
	Version    int64
	Phase      string
	Token      [16]byte
	ExpiresAt  time.Time
}

// Execution supplies Record capabilities bound to one Workflow transaction.
type Execution struct {
	Claim           func(context.Context, time.Duration) (*Lease, error)
	LoadCheckpoints func(context.Context, Lease) ([]string, error)
}

var (
	ErrLeaseLost           = errors.New("Book deletion lease is no longer current")
	ErrLeaseOutcomeUnknown = errors.New("Book deletion lease transaction outcome unknown")
)
