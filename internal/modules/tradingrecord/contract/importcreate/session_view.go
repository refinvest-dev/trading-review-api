package importcreate

import (
	"context"
	"encoding/json"
	"time"
)

// Admit requires a Member revision from the caller's verified Import creation authority response.
type Admit func(ctx context.Context, command Command, memberRevision int64) (SessionView, error)

// SessionView is the current read projection after a successful admission commit.
// An HTTP adapter maps it to the public DTO.
type SessionView struct {
	ID, TradingBookID                           string
	SourceTimezone, ReviewTimezone              string
	DeclaredPositionMode, Status                string
	DataPolicyVersion, RetentionPolicy          string
	MaskingPolicyVersion, EvidenceRetention     string
	DeletionPolicyVersion                       string
	Versions                                    json.RawMessage
	CreatedAt                                   time.Time
	ValidationStartedAt, CompletedAt            *time.Time
	Artifacts                                   []ArtifactView
	UploadedArtifactRoles, MissingArtifactRoles []string
	CanValidate                                 bool
	Failure                                     *FailureView
	QualitySummary                              json.RawMessage
	CreatedLedgerRevisionID                     *string
}

type ArtifactView struct {
	ID, ImportSessionID      string
	Role                     string
	Filename                 *string
	ContentType              string
	ByteSize                 int64
	SHA256, DialectCandidate string
	RetentionStatus          string
	RawReparseAvailable      bool
	RawExpiresAt, UploadedAt time.Time
	DeletedAt                *time.Time
}

type FailureView struct {
	Code, UserAction string
	Retryable        bool
	OccurredAt       time.Time
}
