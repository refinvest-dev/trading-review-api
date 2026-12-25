// Package publication is what a Worker calls to turn a completed Compute job into the result of its Run (D14):
// receive it into a sealed stage, publish the stage and acknowledge the result to Compute.
package publication

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis publication settings")
	// ErrUnavailable is a temporary failure. What was claimed is taken again after its lease.
	ErrUnavailable = errors.New("analysis publication unavailable")
	// ErrNeedsOperator reports, after the outcome is stored, something retries do not mend. It is returned as
	// one of the four reasons below, which a Worker turns into alerts.
	ErrNeedsOperator = errors.New("analysis result needs an operator")
	// ErrHeld is a Run whose result can no longer be judged: Compute does not have the completed job, reports
	// another attempt, or what is stored for it no longer agrees. The Run stays RUNNING, and the held count of
	// tracking has it.
	ErrHeld = fmt.Errorf("result is held: %w", ErrNeedsOperator)
	// ErrAccessRefused is Compute refusing the internal credential or route. It is a deployment fault.
	ErrAccessRefused = fmt.Errorf("compute refused access: %w", ErrNeedsOperator)
	// ErrDefect is a Run closed because the descriptor is not the one of its job.
	ErrDefect = fmt.Errorf("run closed as a defect: %w", ErrNeedsOperator)
	// ErrAcknowledgement is Compute not taking the acknowledgement of a result that is already published or
	// discarded here. The Run is not affected.
	ErrAcknowledgement = fmt.Errorf("compute did not take an acknowledgement: %w", ErrNeedsOperator)
)

// Tick handles at most one due item: a result to receive, a sealed stage to publish or an acknowledgement to send.
// handled is false when nothing was due.
type Tick func(context.Context) (handled bool, err error)
