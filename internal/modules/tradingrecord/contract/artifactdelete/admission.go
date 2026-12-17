// Package artifactdelete defines the in-process Raw-only admission contract.
package artifactdelete

import (
	"context"
	"errors"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

type Command struct {
	OwnerID    int64
	ArtifactID int64
	Key        string
}

// Input is the decoded internal request. The owner comes from the verified delegation.
type Input struct {
	ArtifactID int64
	Key        string
}

type Receipt struct {
	ID                 int64
	ArtifactID         int64
	Generation         int64
	State              string
	Affected           AffectedResources
	RequestedAt        time.Time
	RevokedAt          time.Time
	UpdatedAt          time.Time
	CompletedAt        *time.Time
	FailureCode        *string
	VerifiedComponents []string
}

type AffectedResources struct {
	Accounts         int64
	Books            int64
	ImportSessions   int64
	Artifacts        int64
	LedgerRevisions  int64
	AnalysisRuns     int64
	ReprocessingRuns int64
	SnapshotStatus   string
}

// Execute accepts a Member revision already checked by the authority and an
// allocated request ID. Pass zero only when resolving a stored receipt.
type Execute func(ctx context.Context, cmd Command, revision, requestID int64) (Receipt, error)

// ExecuteAuthorized takes a Member revision already checked by the authority.
// It prepares the request ID itself, after replay and the live target are checked.
type ExecuteAuthorized func(ctx context.Context, cmd Command, revision int64) (Receipt, error)

func (c Command) Validate() error {
	if c.OwnerID <= 0 || c.ArtifactID <= 0 {
		return ErrInvalidArgument
	}
	if !idempotency.ValidKey(c.Key) {
		return ErrInvalidKey
	}

	return nil
}

var (
	ErrInvalidArgument      = errors.New("invalid raw artifact deletion input")
	ErrInvalidKey           = errors.New("invalid raw artifact deletion key")
	ErrIDRequired           = errors.New("raw artifact deletion needs a request ID")
	ErrNotFound             = errors.New("raw artifact not found")
	ErrDeleted              = errors.New("raw artifact deletion target blocked")
	ErrConflict             = errors.New("raw artifact deletion key payload conflict")
	ErrConcurrent           = errors.New("concurrent raw artifact deletion change")
	ErrIntegrity            = errors.New("raw artifact deletion storage inconsistent")
	ErrUnavailable          = errors.New("raw artifact deletion storage unavailable")
	ErrAuthorityDenied      = errors.New("raw artifact deletion Member authority denied")
	ErrAuthorityUnavailable = errors.New("raw artifact deletion Member authority unavailable")
	ErrOutcomeUnknown       = errors.New("raw artifact deletion admission outcome unknown")
)
