// Package domain owns the admitted AnalysisRun and its identity (ADR-102). It has no SQL, HTTP or
// clock.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"time"

	shared "github.com/refinvest-dev/trading-review-api/internal/modules/analysis/internal/domain"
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
	StageQueued   = "QUEUED"
	StageTerminal = "TERMINAL"
)

var (
	runningStages = []string{"DISPATCHING", "RECONSTRUCTING_REVIEW_UNITS", "CALCULATING_METRICS",
		"BUILDING_EVIDENCE", "PERSISTING_RESULT"}
	qualityStatuses = []string{"PENDING", "ACCEPTABLE", "ACCEPTABLE_WITH_EXCLUSIONS", "REJECTED"}
)

// Run is one analysis of a published Revision. Everything up to Status is fixed at admission. The
// transitions arrive with the Worker.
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
	if ownerID <= 0 || revisionID == "" || !shared.IsSHA256(versionSetHash) || !shared.IsSHA256(configHash) {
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

// NewParams are the facts an admission pins.
type NewParams struct {
	ID                        int64
	OwnerID                   int64
	BookID                    int64
	SessionID                 int64
	RevisionID                string
	LedgerContentHash         string
	ManifestHash              string
	QualityStatus             string
	VersionSet                shared.VersionSet
	Config                    shared.Config
	PublishAsLatest           bool
	SessionDeletionGeneration int64
	BookDeletionGeneration    int64
	RetryOfRunID              int64
	PreparationTimeout        time.Duration
}

// New is a PENDING Run waiting in the queue.
func New(p NewParams, now time.Time) (Run, error) {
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

// Validate checks that the pinned documents still produce the stored hashes and that the state is one
// a Run can be in.
func (r Run) Validate() error {
	if r.ID <= 0 || r.OwnerID <= 0 || r.BookID <= 0 || r.SessionID <= 0 || r.RevisionID == "" ||
		!shared.IsSHA256(r.LedgerContentHash) || !shared.IsSHA256(r.ManifestHash) ||
		!slices.Contains(qualityStatuses, r.QualityStatus) ||
		r.SessionDeletionGeneration < 0 || r.BookDeletionGeneration < 0 || r.RetryOfRunID < 0 || r.Version < 0 ||
		r.CreatedAt.IsZero() || r.UpdatedAt.Before(r.CreatedAt) || !r.PreparationDeadline.After(r.CreatedAt) {
		return ErrInvalidRun
	}

	versionSet, err := shared.ParseVersionSet(r.VersionSet)
	if err != nil || versionSet.DeclaredHash() != r.VersionSetHash {
		return ErrInvalidRun
	}
	if computed, err := versionSet.ComputedHash(); err != nil || computed != r.VersionSetHash {
		return ErrInvalidRun
	}
	config, err := shared.ParseConfig(r.Config)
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
		if r.ProgressStage != StageQueued && r.ProgressStage != "DISPATCHING" {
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
