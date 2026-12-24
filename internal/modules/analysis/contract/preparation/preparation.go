// Package preparation is what a Worker asks to make the input files of an admitted Run: build them from its
// Revision, keep them encrypted and bind them to the Run. It issues no grant, calls no Compute and stores no
// Run state other than the binding.
package preparation

import (
	"context"
	"errors"

	"github.com/refinvest-dev/trading-review-api/internal/modules/analysis/contract/analyticsinput"
)

var (
	ErrInvalidArgument = errors.New("invalid analysis preparation command")
	// ErrUnavailable is a temporary failure. Calling again continues from what was stored.
	ErrUnavailable = errors.New("analysis preparation unavailable")
	// ErrOutcomeUnknown is a commit that may have happened. Calling again finds out.
	ErrOutcomeUnknown = errors.New("analysis preparation outcome unknown")
)

type State string

const (
	// Bound means both files are stored and bound to the Run.
	Bound State = "BOUND"
	// Failed is a decided failure of the Run. This capability does not store it.
	Failed State = "FAILED"
	// Obsolete means the Run needs no preparation: it is gone or no longer PENDING, or a parent of its
	// Revision is inactive or being deleted. It is not a failure.
	Obsolete State = "OBSOLETE"
)

// Failure codes are values of the public TradingReviewFailureCode (ADR-102, ADR-105).
const (
	CodeTemporaryDependency = "TEMPORARY_DEPENDENCY_FAILURE"
	CodeSchemaUnsupported   = "INPUT_SCHEMA_UNSUPPORTED"
	CodeInputTooLarge       = "ANALYTICS_INPUT_TOO_LARGE"
	CodeEvidenceReference   = "EVIDENCE_REFERENCE_INVALID"
	CodeInternal            = "INTERNAL_ERROR"
	CodeContentLength       = "INPUT_CONTENT_LENGTH_MISMATCH"
	CodeContentHash         = "INPUT_CONTENT_HASH_MISMATCH"
)

type Failure struct {
	Code      string
	Retryable bool
}

// Input is what is bound to a Run.
type Input struct {
	RunID                  int64
	RevisionID             string
	AnalysisInputHash      string
	InputIdentityJSON      []byte
	CapabilitySnapshot     []string
	LedgerRevisionContent  analyticsinput.Artifact
	ReconciliationManifest analyticsinput.Artifact
}

// Result has a Failure only when State is Failed and an Input only when it is Bound.
type Result struct {
	State   State
	Failure *Failure
	Input   *Input
}

// Claim names a Run and the Worker claim its preparation runs under. Epoch and Nonce are zero for a Run that
// no Worker claimed.
type Claim struct {
	RunID int64
	Epoch int64
	Nonce string
}

// Prepare binds the input files of one PENDING Run that has not been sent to Compute. The binding is written
// only while the claim is current. It is safe to call again and by two callers at once. For a bound Run it
// rebuilds a file that is lost or damaged.
type Prepare func(ctx context.Context, claim Claim) (Result, error)

// Restore rebuilds a lost or damaged input file of a bound Run that is PENDING or RUNNING, so that it can be
// granted again. It never binds, stores nothing about the Run and has no deadline: a create whose outcome is
// unknown is resent after the preparation deadline.
type Restore func(ctx context.Context, runID int64) (Result, error)

// SweepTemporaries removes the unfinished files that no writer holds and returns how many.
type SweepTemporaries func(ctx context.Context) (int, error)
