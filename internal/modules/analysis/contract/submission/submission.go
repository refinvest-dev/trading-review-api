// Package submission is what a Worker calls to take admitted Runs to a confirmed Compute job (D9): prepare the
// input files, send the create and store what Compute answered. Polling and results are not part of it.
package submission

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis submission settings")
	// ErrUnavailable is a temporary failure. What was claimed is taken again after its lease.
	ErrUnavailable = errors.New("analysis submission unavailable")
	// ErrNeedsOperator reports, after the outcome is stored, something retries do not mend: Compute refused
	// the internal credential or route, refused the create as a server defect, or the create of a Run is held
	// with an unknown outcome.
	ErrNeedsOperator = errors.New("analysis dispatch needs an operator")
)

// Tick takes at most one due Run one stage further. handled is false when nothing was due.
type Tick func(context.Context) (handled bool, err error)
