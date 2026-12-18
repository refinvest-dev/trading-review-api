package compute

import (
	"context"
	"encoding/json"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/artifactgrant"
)

// StatusQuery names the job and the identity its reply has to echo.
type StatusQuery struct {
	JobID, DispatchID, RunID                     string
	ResultSchemaVersion, ResultHashSpecification string
}

type StatusOutcome int

const (
	// StatusUnavailable covers lost, unreadable and temporary replies.
	StatusUnavailable StatusOutcome = iota
	StatusFound
	// StatusRefused means the reply can never become acceptable.
	StatusRefused
)

type JobState string

const (
	JobPending   JobState = "PENDING"
	JobRunning   JobState = "RUNNING"
	JobCompleted JobState = "COMPLETED"
	JobFailed    JobState = "FAILED"
	JobCancelled JobState = "CANCELLED"
)

type GrantAction string

const (
	NoGrantAction       GrantAction = "NONE"
	ReplaceQueuedGrants GrantAction = "REPLACE_QUEUED_GRANTS"
	StartRetryAttempt   GrantAction = "START_RETRY_ATTEMPT"
)

type Job struct {
	Outcome StatusOutcome
	// Code explains a refusal.
	Code string

	State                             JobState
	AttemptToken                      string
	DeletionGeneration, GrantRevision int64
	InputSetHash, HashSpecification   string
	TargetVersionSet                  json.RawMessage
	GrantAction                       GrantAction
	// GrantDeadline is zero when Compute waits for no grant.
	GrantDeadline time.Time
	FailureCode   string
}

// GrantUpdate is one conditional replacement of a job's grants.
type GrantUpdate struct {
	JobID, UpdateKey                       string
	Mode                                   GrantAction
	ExpectedGrantRevision                  int64
	ExpectedAttemptToken, NextAttemptToken string
	InputFingerprint, VersionSetHash       string
	DeletionGeneration                     int64
	Grants                                 []artifactgrant.Grant
}

type UpdateOutcome int

const (
	// UpdateUnknown covers lost and temporary replies; the next status shows what happened.
	UpdateUnknown UpdateOutcome = iota
	UpdateAccepted
	// UpdateConflict means the job no longer matches the expected state.
	UpdateConflict
	UpdateRefused
)

type NormalizationPoller interface {
	Status(context.Context, StatusQuery) Job
	UpdateGrants(context.Context, GrantUpdate) UpdateOutcome
}
