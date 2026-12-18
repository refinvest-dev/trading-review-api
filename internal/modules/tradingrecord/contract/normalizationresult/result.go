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

// Tick receives, verifies and publishes at most one completed result and reports whether it claimed one. The
// acknowledgement it leaves is delivered by normalizationack.
type Tick func(context.Context) (bool, error)
