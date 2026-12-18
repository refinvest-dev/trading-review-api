// Package normalizationdispatch defines one tick of the Normalization submit Worker.
package normalizationdispatch

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid Normalization dispatch settings")
	// ErrUnavailable is safe to retry on a later tick.
	ErrUnavailable = errors.New("normalization dispatch is unavailable")
)

// Tick submits or reconciles at most one dispatch and reports whether it claimed one.
type Tick func(context.Context) (bool, error)
