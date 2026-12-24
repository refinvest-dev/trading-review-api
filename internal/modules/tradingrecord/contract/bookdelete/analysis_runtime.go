package bookdelete

import (
	"context"
	"errors"
	"time"
)

// AnalysisRuntimeTarget is one Analysis Run that Compute may hold, with the input identity of its deletion.
type AnalysisRuntimeTarget struct {
	RunID      int64
	RevisionID string
}

// AnalysisRuntimePlan holds at most one Run. A nil Target means no captured Run is waiting for Compute, which
// is not evidence about any other component.
type AnalysisRuntimePlan struct {
	Target        *AnalysisRuntimeTarget
	ExecuteBefore time.Time
}

// AnalysisRuntimeDeletion carries the identity of the deletion request. Generation is the request's own, not the
// execution fence of the Run.
type AnalysisRuntimeDeletion struct {
	RequestID  int64
	Generation int64
	Target     AnalysisRuntimeTarget
}

// AnalysisRuntimeResult is what Compute answered: absent since a time, or pending with a time to ask again.
type AnalysisRuntimeResult = NormalizationResult

type PurgeAnalysisRuntime func(context.Context, AnalysisRuntimeDeletion) (AnalysisRuntimeResult, error)

var (
	ErrAnalysisRuntimeConfig      = errors.New("invalid Analytics deletion client configuration")
	ErrAnalysisRuntimeUnavailable = errors.New("Analytics runtime deletion could not be confirmed")
	ErrAnalysisRuntimeReceipt     = errors.New("Analytics runtime deletion returned an invalid receipt")
	// ErrAnalysisRuntimeConflict means Compute holds another input identity for the Run. Asking again cannot
	// change that, and no rule says how to settle it, so the request is held.
	ErrAnalysisRuntimeConflict = errors.New("Analytics runtime deletion identity conflict")
)
