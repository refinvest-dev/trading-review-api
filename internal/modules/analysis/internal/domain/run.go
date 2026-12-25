package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/refinvest-dev/trading-review-api/internal/platform/canonicaljson"
)

var ErrInvalidRun = errors.New("invalid analysis run")

// Public Run states.
const (
	StatusPending   = "PENDING"
	StatusRunning   = "RUNNING"
	StatusCompleted = "COMPLETED"
	StatusFailed    = "FAILED"
)

const (
	StageQueued           = "QUEUED"
	StageDispatching      = "DISPATCHING"
	StagePersistingResult = "PERSISTING_RESULT"
	StageTerminal         = "TERMINAL"
)

var (
	runningStages = []string{StageDispatching, "RECONSTRUCTING_REVIEW_UNITS", "CALCULATING_METRICS",
		"BUILDING_EVIDENCE", StagePersistingResult}
	qualityStatuses = []string{"PENDING", "ACCEPTABLE", "ACCEPTABLE_WITH_EXCLUSIONS", "REJECTED"}
)

// Run is one analysis of a published Revision. Everything up to Status is fixed at admission.
type Run struct {
	ID                int64
	OwnerID           int64
	BookID            int64
	SessionID         int64
	RevisionID        string
	LedgerContentHash string
	ManifestHash      string
	QualityStatus     string

	VersionSet      []byte
	VersionSetHash  string
	Config          []byte
	ConfigHash      string
	LogicalKey      string
	PublishAsLatest bool

	SessionDeletionGeneration int64
	BookDeletionGeneration    int64

	// RetryOfRunID is the latest failed Run of the same logical execution; zero when there is none.
	RetryOfRunID        int64
	PreparationDeadline time.Time
	CreatedAt           time.Time

	Status        string
	ProgressStage string
	Failure       *Failure
	UpdatedAt     time.Time
	CompletedAt   *time.Time
	Version       int64
}

type Failure struct {
	Code      string
	Retryable bool
}

// LogicalKey is analysisLogicalKey. ownerScope is the decimal Member ID as a string.
func LogicalKey(ownerID int64, revisionID, versionSetHash, configHash string) (string, error) {
	if ownerID <= 0 || revisionID == "" || !IsSHA256(versionSetHash) || !IsSHA256(configHash) {
		return "", ErrInvalidRun
	}

	raw, err := canonicaljson.Marshal(map[string]any{
		"ownerScope":              strconv.FormatInt(ownerID, 10),
		"ledgerRevisionId":        revisionID,
		"analyticsVersionSetHash": versionSetHash,
		"analysisConfigHash":      configHash,
	})
	if err != nil {
		return "", ErrInvalidRun
	}
	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:]), nil
}

// RunParams are the facts an admission pins.
type RunParams struct {
	ID                        int64
	OwnerID                   int64
	BookID                    int64
	SessionID                 int64
	RevisionID                string
	LedgerContentHash         string
	ManifestHash              string
	QualityStatus             string
	VersionSet                VersionSet
	Config                    Config
	PublishAsLatest           bool
	SessionDeletionGeneration int64
	BookDeletionGeneration    int64
	RetryOfRunID              int64
	PreparationTimeout        time.Duration
}

// NewRun is a PENDING Run waiting in the queue.
func NewRun(p RunParams, now time.Time) (Run, error) {
	versionSet, err := p.VersionSet.CanonicalJSON()
	if err != nil {
		return Run{}, ErrInvalidRun
	}
	versionSetHash, err := p.VersionSet.ComputedHash()
	if err != nil {
		return Run{}, ErrInvalidRun
	}
	key, err := LogicalKey(p.OwnerID, p.RevisionID, versionSetHash, p.Config.Hash())
	if err != nil || p.PreparationTimeout <= 0 {
		return Run{}, ErrInvalidRun
	}

	// Stored times have microseconds, so the returned Run equals the one read back.
	at := now.UTC().Truncate(time.Microsecond)
	run := Run{
		ID:                        p.ID,
		OwnerID:                   p.OwnerID,
		BookID:                    p.BookID,
		SessionID:                 p.SessionID,
		RevisionID:                p.RevisionID,
		LedgerContentHash:         p.LedgerContentHash,
		ManifestHash:              p.ManifestHash,
		QualityStatus:             p.QualityStatus,
		VersionSet:                versionSet,
		VersionSetHash:            versionSetHash,
		Config:                    p.Config.CanonicalJSON(),
		ConfigHash:                p.Config.Hash(),
		LogicalKey:                key,
		PublishAsLatest:           p.PublishAsLatest,
		SessionDeletionGeneration: p.SessionDeletionGeneration,
		BookDeletionGeneration:    p.BookDeletionGeneration,
		RetryOfRunID:              p.RetryOfRunID,
		PreparationDeadline:       at.Add(p.PreparationTimeout),
		CreatedAt:                 at,
		Status:                    StatusPending,
		ProgressStage:             StageQueued,
		UpdatedAt:                 at,
	}

	return run, run.Validate()
}

// InputBound records that the input files of the Run are bound to it (ADR-105). The public state stays
// PENDING. Version counts what a Worker did to the Run: deletion holds a Run whose version is not zero, because
// it cannot yet prove what the Run left outside the database.
func (r Run) InputBound(now time.Time) Run {
	return r.changed(now)
}

// Dispatching records that a create of the Compute job may be sent. The public state stays PENDING until a job
// is confirmed (ADR-102).
func (r Run) Dispatching(now time.Time) Run {
	r.ProgressStage = StageDispatching

	return r.changed(now)
}

// Started records the confirmed Compute job of a PENDING Run.
func (r Run) Started(now time.Time) Run {
	r.Status, r.ProgressStage = StatusRunning, StageDispatching

	return r.changed(now)
}

// ResultReady records that Compute completed the job of a RUNNING Run and its result is not yet published.
func (r Run) ResultReady(now time.Time) Run {
	r.ProgressStage = StagePersistingResult

	return r.changed(now)
}

// Complete closes a RUNNING Run whose result is published in the same transaction. The result takes CompletedAt as
// its time of publication (ADR-106).
func (r Run) Complete(now time.Time) Run {
	r.Status = StatusCompleted

	return r.closed(now)
}

// Fail closes a Run that is not terminal.
func (r Run) Fail(failure Failure, now time.Time) Run {
	r.Status, r.Failure = StatusFailed, &failure

	return r.closed(now)
}

func (r Run) closed(now time.Time) Run {
	r.ProgressStage = StageTerminal
	r = r.changed(now)
	completed := r.UpdatedAt
	r.CompletedAt = &completed

	return r
}

// TakesLatest reports whether the Run, once completed, becomes the latest analysis of its Book (ADR-102).
// latestRevisionID is the latest Revision of the Book and current the Run its pointer names, or nil.
func (r Run) TakesLatest(latestRevisionID string, current *Run) bool {
	if !r.PublishAsLatest || r.RevisionID != latestRevisionID {
		return false
	}
	if current == nil || current.RevisionID != r.RevisionID {
		return true
	}
	if !current.CreatedAt.Equal(r.CreatedAt) {
		return current.CreatedAt.Before(r.CreatedAt)
	}

	return current.ID < r.ID
}

// changed stamps one Worker transition. UpdatedAt never goes back.
func (r Run) changed(now time.Time) Run {
	if at := now.UTC().Truncate(time.Microsecond); at.After(r.UpdatedAt) {
		r.UpdatedAt = at
	}
	r.Version++

	return r
}

// Validate checks that the pinned documents still produce the stored hashes and that the state is one
// a Run can be in.
func (r Run) Validate() error {
	if r.ID <= 0 || r.OwnerID <= 0 || r.BookID <= 0 || r.SessionID <= 0 || r.RevisionID == "" ||
		!IsSHA256(r.LedgerContentHash) || !IsSHA256(r.ManifestHash) ||
		!slices.Contains(qualityStatuses, r.QualityStatus) ||
		r.SessionDeletionGeneration < 0 || r.BookDeletionGeneration < 0 || r.RetryOfRunID < 0 || r.Version < 0 ||
		r.CreatedAt.IsZero() || r.UpdatedAt.Before(r.CreatedAt) || !r.PreparationDeadline.After(r.CreatedAt) {
		return ErrInvalidRun
	}

	versionSet, err := ParseVersionSet(r.VersionSet)
	if err != nil || versionSet.DeclaredHash() != r.VersionSetHash {
		return ErrInvalidRun
	}
	if computed, err := versionSet.ComputedHash(); err != nil || computed != r.VersionSetHash {
		return ErrInvalidRun
	}
	config, err := ParseConfig(r.Config)
	if err != nil || config.Hash() != r.ConfigHash {
		return ErrInvalidRun
	}
	if key, err := LogicalKey(r.OwnerID, r.RevisionID, r.VersionSetHash, r.ConfigHash); err != nil || key != r.LogicalKey {
		return ErrInvalidRun
	}

	return r.validateState()
}

func (r Run) validateState() error {
	terminal := r.Status == StatusCompleted || r.Status == StatusFailed
	if terminal != (r.CompletedAt != nil) || (r.Status == StatusFailed) != (r.Failure != nil) {
		return ErrInvalidRun
	}

	switch r.Status {
	case StatusPending:
		if r.ProgressStage != StageQueued && r.ProgressStage != StageDispatching {
			return ErrInvalidRun
		}
	case StatusRunning:
		if !slices.Contains(runningStages, r.ProgressStage) {
			return ErrInvalidRun
		}
	case StatusCompleted, StatusFailed:
		if r.ProgressStage != StageTerminal {
			return ErrInvalidRun
		}
	default:
		return ErrInvalidRun
	}

	return nil
}
