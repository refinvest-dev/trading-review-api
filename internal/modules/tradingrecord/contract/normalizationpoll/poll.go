// Package normalizationpoll defines one tick of the Normalization poll Worker.
package normalizationpoll

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid Normalization poll settings")
	// ErrUnavailable is safe to retry on a later tick.
	ErrUnavailable = errors.New("normalization poll is unavailable")
)

// Tick polls at most one submitted job and reports whether it claimed one.
type Tick func(context.Context) (bool, error)
