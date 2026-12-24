// Package tracking is what a Worker calls to follow confirmed Compute jobs until they end (D13): ask for the
// status, renew the input grants of a job that waits for them, start its next attempt, close the Run of a job that
// did not complete, hand a completed one to publication and cancel the job of a Run it closed itself.
package tracking

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis tracking settings")
	// ErrUnavailable is a temporary failure. What was claimed is taken again after its lease.
	ErrUnavailable = errors.New("analysis tracking unavailable")
	// ErrNeedsOperator reports, after the outcome is stored, something retries do not mend. It is returned as
	// one of the three reasons below, which a Worker turns into alerts.
	ErrNeedsOperator = errors.New("analysis job needs an operator")
	// ErrPollHeld is a Run whose job can no longer be judged: Compute does not have it, Compute says it was
	// deleted when it was not, or what is stored for it no longer agrees. The Run stays RUNNING and is not polled
	// again.
	ErrPollHeld = fmt.Errorf("poll is held: %w", ErrNeedsOperator)
	// ErrAccessRefused is Compute refusing the internal credential or route. It is a deployment fault.
	ErrAccessRefused = fmt.Errorf("compute refused access: %w", ErrNeedsOperator)
	// ErrDefect is a Run closed for something neither side should have done: an answer that disagrees with what
	// was sent, a grant update refused as a server fault, a cancelled job that nobody deleted, or a failure code
	// outside the public ones.
	ErrDefect = fmt.Errorf("run closed as a defect: %w", ErrNeedsOperator)
)

// Tick takes at most one due job one step: it polls it, or sends the cancellation of it. handled is false when
// nothing was due.
type Tick func(context.Context) (handled bool, err error)

// CountHeld is the number of Runs that wait for a person because their poll is held. A Worker asks regularly, so
// the alert does not depend on the one tick that held a Run.
type CountHeld func(context.Context) (int, error)
