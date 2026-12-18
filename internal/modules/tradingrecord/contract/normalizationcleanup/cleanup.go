// Package normalizationcleanup defines one tick of the Normalization cleanup.
package normalizationcleanup

import (
	"context"
	"errors"
)

var (
	ErrInvalidArgument = errors.New("invalid Normalization cleanup settings")
	// ErrUnavailable is safe to retry on a later tick.
	ErrUnavailable = errors.New("normalization cleanup is unavailable")
)

// Tick removes one batch of finished working copies and reports whether rows may be left.
type Tick func(context.Context) (bool, error)
