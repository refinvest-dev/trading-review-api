// Package normalizationresult defines one tick of the Normalization result Worker.
package normalizationresult

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid Normalization result settings")
	// ErrUnavailable is safe to retry on a later tick.
	ErrUnavailable = errors.New("normalization result receipt is unavailable")
)

// Tick receives and verifies at most one completed result and reports whether it claimed one. It publishes nothing.
type Tick func(context.Context) (bool, error)
