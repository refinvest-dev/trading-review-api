// Package normalizationack defines one tick of the Normalization acknowledgement Worker.
package normalizationack

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid Normalization acknowledgement settings")
	// ErrUnavailable is safe to retry on a later tick.
	ErrUnavailable = errors.New("normalization acknowledgement is unavailable")
)

// Tick delivers at most one due acknowledgement and reports whether it claimed one.
type Tick func(context.Context) (bool, error)
