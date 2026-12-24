// Package submission is what a Worker calls to take admitted Runs to a confirmed Compute job (D9): prepare the
// input files, send the create and store what Compute answered. Polling and results are not part of it.
package submission

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis submission settings")
	// ErrUnavailable is a temporary failure. What was claimed is taken again after its lease.
	ErrUnavailable = errors.New("analysis submission unavailable")
	// ErrNeedsOperator reports, after the outcome is stored, something retries do not mend. It is returned as
	// one of the three reasons below, which a Worker turns into alerts.
	ErrNeedsOperator = errors.New("analysis dispatch needs an operator")
	// ErrCreateHeld is a Run whose create has an unknown outcome and is no longer sent. A person has to find
	// out whether Compute has its job (ADR-105).
	ErrCreateHeld = fmt.Errorf("create is held: %w", ErrNeedsOperator)
	// ErrAccessRefused is Compute refusing the internal credential or route. It is a deployment fault.
	ErrAccessRefused = fmt.Errorf("compute refused access: %w", ErrNeedsOperator)
	// ErrDefect is a Run closed with INTERNAL_ERROR: what is stored disagrees with itself, or Compute refused
	// the create as a server fault.
	ErrDefect = fmt.Errorf("run closed as a defect: %w", ErrNeedsOperator)
)

// Tick takes at most one due Run one stage further. handled is false when nothing was due.
type Tick func(context.Context) (handled bool, err error)

// CountHeld is the number of Runs that wait for a person because their create is held. A Worker asks
// regularly, so the alert does not depend on the one tick that held a Run.
type CountHeld func(context.Context) (int, error)
