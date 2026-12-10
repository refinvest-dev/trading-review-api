package bookdelete

import (
	"context"
	"errors"
	"time"
)

type RunCopyPlan struct {
	RunID         string
	ExecuteBefore time.Time
}

type SessionCopyPlan struct {
	SessionID     int64
	ExecuteBefore time.Time
	HasCandidates bool
}

type ArtifactCopyKind string

const (
	RawSlotCopy        ArtifactCopyKind = "RAW_SLOT"
	LegacyArtifactCopy ArtifactCopyKind = "ARTIFACT"
)

type ArtifactCopyTarget struct {
	Kind       ArtifactCopyKind
	ArtifactID int64
	SessionID  int64
	Role       string
	ObjectKey  string
}

type ArtifactCopyPlan struct {
	Target        ArtifactCopyTarget
	Ready         bool
	ExecuteBefore time.Time
}

type CopyResult uint8

const (
	CopyNoWork CopyResult = iota
	CopyPending
	CopyAbsent
)

// PurgeRunCopy may report CopyAbsent only after verifying the fenced workspace.
type PurgeRunCopy func(context.Context, string) (CopyResult, error)

// PurgeSessionCopy confirms absence from the prepared Core and Go storage roots.
type PurgeSessionCopy func(context.Context, int64) (CopyResult, error)

type PurgeArtifactCopy func(context.Context, ArtifactCopyTarget) (CopyResult, error)

var (
	ErrRunWorkspaceUnavailable      = errors.New("Book deletion Run workspace unavailable")
	ErrSessionWorkspaceUnavailable  = errors.New("Book deletion Session storage unavailable")
	ErrArtifactWorkspaceUnavailable = errors.New("Book deletion artifact copy storage unavailable")
)
