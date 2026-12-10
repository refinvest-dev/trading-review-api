package bookdelete

import (
	"context"
	"errors"
	"time"
)

type NormalizationDeletion struct {
	RequestID  int64
	Generation int64
	Target     NormalizationTarget
}

// NormalizationResult carries either verified absence or a delay for pending work.
type NormalizationResult struct {
	VerifiedAbsentAt time.Time
	RetryAfter       time.Duration
}

func (r NormalizationResult) Valid() bool {
	if !r.VerifiedAbsentAt.IsZero() {
		return r.RetryAfter == 0
	}
	return r.RetryAfter >= time.Second && r.RetryAfter <= time.Minute && r.RetryAfter%time.Second == 0
}

type PurgeNormalization func(context.Context, NormalizationDeletion) (NormalizationResult, error)

var (
	ErrNormalizationConfig      = errors.New("invalid Normalization deletion client configuration")
	ErrNormalizationUnavailable = errors.New("Normalization deletion dependency unavailable")
	ErrNormalizationReceipt     = errors.New("invalid Normalization deletion receipt")
	ErrNormalizationConflict    = errors.New("Normalization deletion identity conflict")
)
